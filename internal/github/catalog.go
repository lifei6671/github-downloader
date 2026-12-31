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
	"time"

	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/store"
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
	IndexSHA                                     string `json:"-"`
	SignedHead                                   string `json:"signed_head,omitempty"`
	SnapshotHash                                 string // Only supplied for a verified local marketplace snapshot.
}
type CatalogFile struct {
	CatalogBinding
	Data         []byte
	CatalogIndex []byte
	IconIndex    []byte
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

type MarketFiles interface {
	CatalogIndex(context.Context, string) ([]byte, error)
	Index(context.Context, string) ([]byte, error)
	Catalog(context.Context, string, string) ([]byte, error)
	IconPart(context.Context, string, int, string) ([]byte, error)
}

type RawCatalogReader func(context.Context, string, string, network.CatalogResource) (*http.Response, error)

// Only ordinary subscriptions and registry verification use REST.
type CatalogReader struct {
	signedOnly bool
	HTTP       HTTPDoer
	Raw        RawCatalogReader
	// Only the built-in marketplace uses the verified public index and parts.
	Market MarketFiles
	Proof  MarketProof
	// Set only for metadata bound by a verified marketplace root.
	MetadataCache *store.Store
}

const repositoryByID = network.RepositoryByIDBase

func (c CatalogReader) read(ctx context.Context, repo, tail string, prior CatalogBinding) (data []byte, h http.Header, err error) {
	if c.Market != nil || network.IsMarketRequest(ctx) {
		return nil, nil, network.ErrMarketAPI
	}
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
	start := time.Now()
	b, _, e := c.read(network.WithRouteStage(ctx, network.MarketIdentity), name, emptyString, prior)
	network.RouteStep(ctx, network.MarketIdentityDone, start, e)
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
	market := c.Market != nil || network.IsMarketRequest(ctx)
	var binding CatalogBinding
	if market {
		if !strings.EqualFold(name, ProjectCatalog) || prior.RepoID != unsetID && !marketIdentity(prior) {
			return CatalogFile{}, ErrCatalogIdentity
		}
		ctx = network.MarketRequest(ctx)
		binding, e = c.discoverMarket(ctx, prior.SignedHead)
		if e != nil && repairableDiscovery(ctx, e) {
			e = errors.Join(ErrMarketDiscovery, e)
		}
	} else {
		binding, e = c.resolveCatalog(ctx, name, prior)
	}
	if e != nil {
		return CatalogFile{}, e
	}
	return c.fetchBinding(ctx, prior, binding, market)
}

func (c CatalogReader) fetchBinding(ctx context.Context, prior, binding CatalogBinding, market bool) (CatalogFile, error) {
	var e error
	// A renewal changes the envelope, not the immutable publication. The
	// caller supplies IndexSHA only after checking the archive and snapshot.
	renewal := market && prior.SignedHead != emptyString && binding.SignedHead != emptyString &&
		prior.SnapshotHash != emptyString && prior.IndexSHA != emptyString && prior.IndexSHA == binding.IndexSHA
	if (binding.SignedHead == prior.SignedHead || renewal) && binding.RepoID == prior.RepoID && (market || binding.Name == prior.Name) && prior.Representation == CatalogMedia && binding.Commit == prior.Commit {
		return CatalogFile{CatalogBinding: binding}, nil
	}
	file := CatalogFile{CatalogBinding: binding}
	file.Data, e = c.catalogData(ctx, &file, prior.SnapshotHash)
	if e != nil {
		return CatalogFile{}, e
	}
	// The signature binds the complete immutable snapshot. No second
	// lookup of a mutable ref is needed after verifying its index.
	if binding.SignedHead != emptyString {
		return file, nil
	}
	var after CatalogBinding
	if market {
		after, e = c.webMarket(ctx)
	} else {
		after, e = c.identity(ctx, binding.Name, CatalogBinding{})
	}
	if e != nil {
		return CatalogFile{}, e
	}
	if after.RepoID != binding.RepoID || after.OwnerID != binding.OwnerID || after.Name != binding.Name {
		return CatalogFile{}, ErrCatalogIdentity
	}
	if market && (after.Commit != binding.Commit || after.IndexSHA != binding.IndexSHA) {
		return CatalogFile{}, ErrMarketMoved
	}
	return file, nil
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
	if prior.RepoID != unsetID && (prior.RepoID != binding.RepoID || prior.OwnerID != binding.OwnerID) {
		return CatalogBinding{}, ErrCatalogIdentity
	}
	reuse := binding.RepoID == prior.RepoID && ValidCommit(prior.Commit) && prior.Representation == CatalogMedia && binding.Name == prior.Name
	if !reuse {
		prior = CatalogBinding{}
	}
	start := time.Now()
	raw, h, e := c.read(network.WithRouteStage(ctx, network.MarketRef), binding.Name, catalogRefPath, prior)
	network.RouteStep(ctx, network.MarketRefDone, start, e)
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
