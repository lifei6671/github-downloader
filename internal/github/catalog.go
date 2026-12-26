package github

import (
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/lifei6671/github-downloader/internal/network"
)

const (
	ProjectCatalog       = network.ProjectCatalog
	CatalogMedia         = network.CatalogMedia
	catalogHost          = "https://github.com/"
	catalogPage          = "/blob/catalog/catalog.json"
	catalogRefPath       = network.CatalogRefPath
	catalogFile          = network.CatalogFilePath
	catalogRef           = "refs/heads/catalog"
	catalogObject        = "commit"
	catalogMetadataLimit = network.CatalogMetadataLimit
	catalogLimit         = network.CatalogLimit
	catalogEncoding      = "Content-Encoding"
	compressed           = "gzip"
	plainEncoding        = "identity"
	invalidSource        = "invalid GitHub catalog address or response"
	changedOwner         = "catalog repository or owner changed"
)

var (
	ErrCatalog         = errors.New(invalidSource)
	ErrCatalogIdentity = errors.New(changedOwner)
)

func ValidCommit(sha string) bool { return network.ValidCatalogCommit(sha) }

type CatalogBinding struct {
	RepoID, OwnerID                              int64
	Name, Commit, ETag, Modified, Representation string
}
type CatalogFile struct {
	CatalogBinding
	Data []byte
}

func CatalogName(input string) (string, error) {
	s := strings.TrimSpace(input)
	if strings.HasPrefix(s, catalogHost) {
		s = strings.TrimSuffix(strings.TrimSuffix(strings.TrimPrefix(s, catalogHost), slash), catalogPage)
	}
	owner, repo, ok := strings.Cut(s, slash)
	if !ok || !validRepo(owner, repo) {
		return emptyString, ErrCatalog
	}
	return s, nil
}

// CatalogReader builds credential-free first-hop requests. Only the registry
// CLI can supply a transport that authenticates the fixed project catalog.
type CatalogReader struct {
	HTTP HTTPDoer
	// Only the desktop's built-in marketplace refresh supplies these routes.
	Market *network.MarketRoutes
}

const repositoryByID = "https://api.github.com/repositories/"

func (c CatalogReader) read(ctx context.Context, repo, tail string, prior CatalogBinding) (data []byte, h http.Header, err error) {
	ctx, cancel := context.WithTimeout(ctx, releaseTimeout)
	defer cancel()
	endpoint := repositoryAPIBase + repo + tail
	if repo == emptyString && prior.RepoID > unsetID {
		endpoint = repositoryByID + strconv.FormatInt(prior.RepoID, decimalBase)
	}
	req, err := apiRequest(network.FirstHop(ctx), endpoint)
	if err != nil {
		return nil, nil, err
	}
	cap := int64(catalogMetadataLimit)
	if strings.HasPrefix(tail, catalogFile) {
		req.Header.Set(headerAccept, CatalogMedia)
		cap = catalogLimit
	}
	conditional := tail == catalogRefPath && prior.ETag != emptyString
	if conditional {
		req.Header.Set(headerIfNoneMatch, prior.ETag)
	}
	res, err := c.HTTP.Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer func() { err = errors.Join(err, res.Body.Close()) }()
	if res.StatusCode == http.StatusNotModified && conditional {
		return nil, res.Header, nil
	}
	if err = network.CheckStatus(res); err != nil {
		return nil, nil, err
	}
	if res.StatusCode != http.StatusOK {
		return nil, nil, ErrCatalog
	}
	var body io.Reader = res.Body
	switch res.Header.Get(catalogEncoding) {
	case compressed:
		z, e := gzip.NewReader(res.Body)
		if e != nil {
			return nil, nil, e
		}
		defer z.Close()
		body = z
	case emptyString, plainEncoding:
	default:
		return nil, nil, ErrCatalog
	}
	data, err = io.ReadAll(io.LimitReader(body, cap+responseOverflowByte))
	if err != nil {
		return nil, nil, err
	}
	if len(data) == emptyCount || int64(len(data)) > cap {
		return nil, nil, ErrCatalog
	}
	return data, res.Header, nil
}
func (c CatalogReader) identity(ctx context.Context, name string, prior CatalogBinding) (CatalogBinding, error) {
	b, _, e := c.read(network.WithRouteStage(ctx, network.MarketIdentity), name, emptyString, prior)
	if e != nil {
		return CatalogBinding{}, e
	}
	var parent struct {
		publicRepository
		Owner struct {
			ID int64 `json:"id"`
		} `json:"owner"`
	}
	if json.Unmarshal(b, &parent) != nil || !parent.public() || parent.ID <= unsetID || parent.Owner.ID <= unsetID || name != emptyString && prior.RepoID == unsetID && !strings.EqualFold(name, parent.FullName) {
		return CatalogBinding{}, ErrCatalogIdentity
	}
	if full, err := CatalogName(parent.FullName); err != nil || full != parent.FullName {
		return CatalogBinding{}, ErrCatalogIdentity
	}
	return CatalogBinding{RepoID: parent.ID, OwnerID: parent.Owner.ID, Name: parent.FullName, Representation: CatalogMedia}, nil
}

// Supply prior validators only after verifying the complete local snapshot.
func (c CatalogReader) Fetch(ctx context.Context, input string, prior CatalogBinding) (CatalogFile, error) {
	name, e := CatalogName(input)
	if e != nil {
		return CatalogFile{}, e
	}
	if name != ProjectCatalog {
		c.Market = nil
	}
	if c.Market != nil && prior.RepoID != unsetID && !marketIdentity(prior) {
		return CatalogFile{}, ErrCatalogIdentity
	}
	binding, e := c.resolveCatalog(ctx, name, prior)
	web := c.Market != nil && marketCanRetry(ctx, e)
	if web {
		network.RouteFallback(ctx, e)
		binding, e = c.webMarket(ctx)
	}
	if e != nil {
		return CatalogFile{}, e
	}
	if binding.RepoID == prior.RepoID && binding.Name == prior.Name && prior.Representation == CatalogMedia && binding.Commit == prior.Commit {
		return CatalogFile{CatalogBinding: binding}, nil
	}
	data, e := c.catalogData(ctx, binding, web)
	if e != nil {
		return CatalogFile{}, e
	}
	var after CatalogBinding
	if !web {
		after, e = c.identity(ctx, binding.Name, CatalogBinding{})
	}
	if web || c.Market != nil && marketCanRetry(ctx, e) {
		network.RouteFallback(ctx, e)
		after, e = c.webMarket(ctx)
	}
	if e != nil {
		return CatalogFile{}, e
	}
	if after.RepoID != binding.RepoID || after.OwnerID != binding.OwnerID || after.Name != binding.Name {
		return CatalogFile{}, ErrCatalogIdentity
	}
	return CatalogFile{binding, data}, nil
}

func (c CatalogReader) resolveCatalog(ctx context.Context, name string, prior CatalogBinding) (CatalogBinding, error) {
	binding, e := c.identity(ctx, name, prior)
	var status *network.StatusError
	if prior.RepoID > unsetID && errors.As(e, &status) && status.Status == http.StatusMovedPermanently {
		// Never follow Location. Only a previously accepted numeric ID can
		// establish the new canonical name and owner.
		network.RouteFallback(ctx, e)
		binding, e = c.identity(ctx, emptyString, prior)
	}
	if e != nil {
		return CatalogBinding{}, e
	}
	if (c.Market != nil && !marketIdentity(binding)) || (prior.RepoID != unsetID && (prior.RepoID != binding.RepoID || prior.OwnerID != binding.OwnerID)) {
		return CatalogBinding{}, ErrCatalogIdentity
	}
	reuse := binding.RepoID == prior.RepoID && ValidCommit(prior.Commit) && prior.Representation == CatalogMedia && binding.Name == prior.Name
	if !reuse {
		prior = CatalogBinding{}
	}
	raw, h, e := c.read(network.WithRouteStage(ctx, network.MarketRef), binding.Name, catalogRefPath, prior)
	if e != nil {
		return CatalogBinding{}, e
	}
	if raw == nil {
		return prior, nil
	}
	var ref struct {
		Ref    string `json:"ref"`
		Object struct {
			Type string `json:"type"`
			SHA  string `json:"sha"`
		} `json:"object"`
	}
	if json.Unmarshal(raw, &ref) != nil || ref.Ref != catalogRef || ref.Object.Type != catalogObject || !ValidCommit(ref.Object.SHA) {
		return CatalogBinding{}, ErrCatalog
	}
	binding.Commit = ref.Object.SHA
	binding.ETag = h.Get(headerETag)
	binding.Modified = h.Get(headerLastModified)
	return binding, nil
}

// MovedCatalogSource resolves a redirect by ID without following Location.
func (c *Client) MovedCatalogSource(ctx context.Context, id int64) (*SubscriptionSource, Repository, error) {
	b, e := (CatalogReader{HTTP: c.HTTP}).identity(ctx, emptyString, CatalogBinding{RepoID: id})
	if e != nil {
		return nil, Repository{}, e
	}
	if b.RepoID != id {
		return nil, Repository{}, ErrSubscriptionIdentity
	}
	owner, name, _ := strings.Cut(b.Name, slash)
	return c.CatalogSource(ctx, owner, name, id)
}
