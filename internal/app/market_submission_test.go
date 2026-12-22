package app

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	auth "github.com/lifei6671/github-downloader/internal/auth/github"
	"github.com/lifei6671/github-downloader/internal/catalog"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/library"
	"github.com/lifei6671/github-downloader/internal/store"
)

const (
	submitLocalName      = "owner/demo"
	submitRepoURL        = "https://github.com/Owner/Demo"
	submitRepoAPI        = "https://api.github.com/repos/owner/demo"
	submitParent         = `{"id":42,"private":false,"visibility":"public","full_name":"Owner/Demo"}`
	submitOther          = `{"id":43,"private":false,"full_name":"Owner/Demo"}`
	submitPrivate        = `{"id":42,"private":true,"full_name":"Owner/Demo"}`
	submitInternal       = `{"id":42,"private":false,"visibility":"internal","full_name":"Owner/Demo"}`
	submitRenamed        = `{"id":42,"private":false,"full_name":"Owner/Renamed"}`
	submitListedID       = 123456
	submitListed         = "example-owner/example-app"
	submitTreeTail       = "/git/trees/master"
	submitIssuesTail     = "/issues"
	submitTree           = `{"truncated":false,"tree":[{"path":"packages/example-owner/example-app.json"}]}`
	submitMergedTree     = `{"truncated":false,"tree":[{"path":"packages/owner/demo.json"}]}`
	submitClear          = "[]"
	submitDuplicate      = `[{"number":10,"title":"[收录] Demo","body":"### GitHub 仓库地址\n\nhttps://github.com/owner/demo"}]`
	submitForm           = "https://github.com/lifei6671/github-downloader-registry/issues/new"
	submitRepositoryKey  = "repository"
	submitTemplateKey    = "template"
	submitTemplate       = "submit-app.yml"
	submitPublicInfo     = `{"id":42,"private":false,"full_name":"Owner/Demo","default_branch":"main","topics":["network-monitor"],"description":"  工具 & GitHub\n#1 + 2?template=other  "}`
	submitIconSide       = 64
	submitIconBranch     = "main"
	submitIconURL        = "https://raw.githubusercontent.com/Owner/Demo/main/logo.png"
	submitIconReadme     = "![Logo](./logo.png)"
	submitReadmeFile     = "/README.md"
	submitCategoryKey    = "category"
	submitDescriptionKey = "description"
	submitIconKey        = "icon"
	submitNetworkName    = "网络工具"
	submitNetworkID      = "network"
	submitNetworkEN      = "Networking"
	submitDevelopment    = "开发工具"
	submitDevelopmentID  = "development"
	submitPrivateLabel   = "私有分组"
	submitPublicText     = "工具 & GitHub #1 + 2?template=other"
	submitNetworkTopic   = "network-monitor"
	submitEditorTopic    = "code-editor"
)

type submissionAPI struct {
	*catalogHTTP
	account          auth.Snapshot
	metadata, issues string
	merged           bool
	authenticated    int
	beforeReply      func()
	checkContext     context.Context
}

func (s *submissionAPI) Snapshot() auth.Snapshot { return s.account }
func (s *submissionAPI) Bind(ctx context.Context, _ uint64) (context.Context, context.CancelFunc) {
	return context.WithCancel(ctx)
}
func (s *submissionAPI) Get(ctx context.Context, gen uint64, endpoint string) (*http.Response, error) {
	if gen != s.account.Generation || (endpoint != submitRepoAPI && !strings.HasSuffix(endpoint, catalogTestRepo)) {
		return nil, github.ErrSubscriptionIdentity
	}
	s.authenticated++
	return submissionResponse(s.metadata), nil
}

func submissionResponse(body string) *http.Response {
	return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}
}

func (s *submissionAPI) Do(req *http.Request) (*http.Response, error) {
	switch {
	case strings.HasSuffix(req.URL.Path, submitTreeTail):
		if s.merged {
			return submissionResponse(submitMergedTree), nil
		}
		return submissionResponse(submitTree), nil
	case strings.HasSuffix(req.URL.Path, submitIssuesTail):
		s.checkContext = req.Context()
		if s.beforeReply != nil {
			s.beforeReply()
		}
		return submissionResponse(s.issues), nil
	default:
		return s.catalogHTTP.Do(req)
	}
}

func TestMarketSubmissionGuardsAndHandoff(t *testing.T) {
	ctx := t.Context()
	a, err := Open(ctx, t.TempDir(), true)
	mustCatalog(t, err)
	defer a.Close()
	api := &submissionAPI{catalogHTTP: marketReader(t), metadata: submitParent, issues: submitClear}
	a.catalog.reader = api
	a.GitHub.Account = api
	a.GitHub.HTTP = api
	id, err := a.Store.AddRepository(ctx, submitLocalName, sampleID42, unsetID, github.Repository{ID: sampleID42, FullName: submitLocalName})
	mustCatalog(t, err)
	opened := emptyString
	launch := func(raw string) error { opened = raw; return nil }
	reject := func(want error) {
		t.Helper()
		err := a.OpenMarketSubmission(ctx, id, sampleID42, api.account.Generation, launch)
		if !errors.Is(err, want) || opened != emptyString {
			t.Fatal(err, want, opened)
		}
	}
	reject(auth.ErrReconnect)
	api.account = auth.Snapshot{Active: true, ID: singleItem, Generation: singleItem}
	if err := a.OpenMarketSubmission(ctx, id, sampleID42, api.account.Generation+singleItem, launch); !errors.Is(err, auth.ErrChanged) {
		t.Fatal(err)
	}
	enabled := a.Preferences()
	disabled := enabled
	disabled.Recommendations = false
	mustCatalog(t, a.Save(ctx, disabled))
	reject(ErrMarketDisabled)
	if api.authenticated != emptyCount || api.calls.Load() != emptyCount {
		t.Fatal(api.authenticated, api.calls.Load())
	}
	mustCatalog(t, a.Save(ctx, enabled))
	for _, bad := range []string{submitPrivate, submitOther, submitInternal, submitRenamed} {
		api.metadata = bad
		reject(github.ErrSubscriptionIdentity)
	}
	if api.calls.Load() != emptyCount {
		t.Fatal(api.calls.Load())
	}
	api.metadata = submitParent
	api.parent = sampleParent
	reject(github.ErrCatalogIdentity)
	api.parent = marketParent
	api.merged = true
	err = a.OpenMarketSubmission(ctx, id, sampleID42, api.account.Generation, launch)
	var listed *MarketListing
	if !errors.As(err, &listed) || listed.Revision != singleItem || opened != emptyString {
		t.Fatal(err, opened)
	}
	api.merged = false
	api.issues = submitDuplicate
	reject(github.ErrMarketPending)
	api.issues = submitClear
	check, cancel := context.WithCancel(ctx)
	defer cancel()
	api.beforeReply = cancel
	if err := a.OpenMarketSubmission(check, id, sampleID42, api.account.Generation, launch); !errors.Is(err, context.Canceled) || opened != emptyString {
		t.Fatal(err, opened)
	}
	api.beforeReply = func() { api.account.Generation++ }
	reject(auth.ErrChanged)
	api.beforeReply = func() { mustCatalog(t, a.Save(ctx, disabled)) }
	reject(ErrMarketDisabled)
	mustCatalog(t, a.Save(ctx, enabled))
	api.beforeReply = func() {
		mustCatalog(t, a.Save(ctx, disabled))
		if !errors.Is(api.checkContext.Err(), context.Canceled) {
			t.Fatal(api.checkContext.Err())
		}
		mustCatalog(t, a.Save(ctx, enabled))
	}
	reject(ErrMarketDisabled)
	api.beforeReply = nil
	if err := a.OpenMarketSubmission(ctx, id, sampleID42, api.account.Generation, func(string) error { return io.ErrClosedPipe }); !errors.Is(err, ErrMarketBrowser) {
		t.Fatal(err)
	}
	mustCatalog(t, a.OpenMarketSubmission(ctx, id, sampleID42, api.account.Generation, launch))
	u, err := url.Parse(opened)
	mustCatalog(t, err)
	q := u.Query()
	u.RawQuery = emptyString
	if u.String() != submitForm || q.Get(submitRepositoryKey) != submitRepoURL || q.Get(submitTemplateKey) != submitTemplate {
		t.Fatal(opened)
	}
	opened = emptyString
	api.beforeReply = func() {
		mustCatalog(t, a.Store.RemoveEntry(ctx, id))
		restored, err := a.Store.AddRepository(ctx, submitLocalName, sampleID42, unsetID, github.Repository{ID: sampleID42, FullName: submitLocalName})
		mustCatalog(t, err)
		if restored != id {
			t.Fatal(id, restored)
		}
	}
	reject(github.ErrSubscriptionIdentity)
	api.beforeReply = nil
	mustCatalog(t, a.OpenMarketSubmission(ctx, id, sampleID42, api.account.Generation, launch))
	if opened == emptyString {
		t.Fatal(submitForm)
	}
	opened = emptyString
	api.beforeReply = func() { mustCatalog(t, a.Store.RemoveEntry(ctx, id)) }
	reject(github.ErrSubscriptionIdentity)
}

type submissionImage string

func (data submissionImage) DoIcon(req *http.Request) (*http.Response, error) {
	if strings.HasSuffix(req.URL.Path, submitReadmeFile) {
		return submissionResponse(submitIconReadme), nil
	}
	if !strings.EqualFold(req.URL.String(), submitIconURL) {
		return nil, github.ErrSubscriptionIdentity
	}
	return submissionResponse(string(data)), nil
}

func TestMarketSubmissionPublicSuggestions(t *testing.T) {
	ctx := t.Context()
	a, err := Open(ctx, t.TempDir(), true)
	mustCatalog(t, err)
	defer a.Close()
	api := &submissionAPI{catalogHTTP: marketReader(t), metadata: submitPublicInfo, issues: submitClear, account: auth.Snapshot{Active: true, ID: singleItem, Generation: singleItem}}
	a.catalog.reader = api
	a.GitHub.Account = api
	c, err := a.Store.SaveCategory(ctx, store.Category{Name: submitPrivateLabel})
	mustCatalog(t, err)
	id, err := a.Store.AddRepository(ctx, submitLocalName, sampleID42, c.ID, github.Repository{ID: sampleID42, FullName: submitLocalName, Description: submitPrivateLabel})
	mustCatalog(t, err)
	var imageBytes bytes.Buffer
	mustCatalog(t, png.Encode(&imageBytes, image.NewRGBA(image.Rect(emptyCount, emptyCount, submitIconSide, submitIconSide))))
	a.Library.Icons = library.NewIcons(a.Store, submissionImage(imageBytes.String()), t.TempDir())
	if id == sampleID42 {
		t.Fatal(id)
	}
	_, err = a.Library.Icons.Refresh(ctx, id, submitLocalName, submitIconBranch, nil)
	mustCatalog(t, err)
	check := func(category, description, icon string) {
		t.Helper()
		var opened string
		mustCatalog(t, a.OpenMarketSubmission(ctx, id, sampleID42, api.account.Generation, func(raw string) error { opened = raw; return nil }))
		u, err := url.Parse(opened)
		mustCatalog(t, err)
		q := u.Query()
		if q.Get(submitCategoryKey) != category || q.Get(submitDescriptionKey) != description || q.Get(submitIconKey) != icon || q.Has(submitIconKey) != (icon != emptyString) || q.Get(submitTemplateKey) != submitTemplate || strings.Contains(u.String(), url.QueryEscape(submitPrivateLabel)) {
			t.Fatal(opened)
		}
	}
	check(submitNetworkName, submitPublicText, submitIconURL)
	_, err = a.Library.Icons.SetLocal(ctx, id, submitLocalName, imageBytes.Bytes())
	mustCatalog(t, err)
	check(submitNetworkName, submitPublicText, emptyString)
	api.metadata = submitParent
	check(emptyString, emptyString, emptyString)
	c.Name = submitDevelopmentID
	_, err = a.Store.SaveCategory(ctx, c)
	mustCatalog(t, err)
	check(submitDevelopment, emptyString, emptyString)
}

func TestMarketSubmissionCategory(t *testing.T) {
	list := []catalog.Category{{ID: submitNetworkID, Name: submitNetworkName}}
	if submissionCategory(list, nil, submitNetworkEN) != submitNetworkName ||
		submissionCategory(list, []string{submitNetworkTopic, submitEditorTopic}, submitNetworkName) != emptyString ||
		submissionCategory(list, []string{submitEditorTopic}, submitNetworkName) != emptyString {
		t.Fatal(list)
	}
}

func TestMarketSubmissionAlreadyPublished(t *testing.T) {
	ctx := t.Context()
	a, err := Open(ctx, t.TempDir(), true)
	mustCatalog(t, err)
	defer a.Close()
	api := &submissionAPI{catalogHTTP: marketReader(t), metadata: catalogParent, account: auth.Snapshot{Active: true, ID: singleItem, Generation: singleItem}}
	a.catalog.reader = api
	a.GitHub.Account = api
	id, err := a.Store.AddRepository(ctx, submitListed, submitListedID, unsetID, github.Repository{ID: submitListedID, FullName: submitListed})
	mustCatalog(t, err)
	reject := func() {
		t.Helper()
		err := a.OpenMarketSubmission(ctx, id, submitListedID, api.account.Generation, func(raw string) error { t.Fatal(raw); return nil })
		var listing *MarketListing
		if !errors.Is(err, github.ErrMarketListed) || !errors.As(err, &listing) || listing.Revision != singleItem {
			t.Fatal(err)
		}
	}
	reject()
	_, err = a.MarketView(ctx, MarketStart)
	mustCatalog(t, err)
	reject()
}
