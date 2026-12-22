package github

import (
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

const (
	formTestPath               = "packages/owner/demo.json"
	formTestTree               = `{"truncated":false,"tree":[{"path":"packages/owner/demo2.json"}]}`
	formTestListed             = `{"truncated":false,"tree":[{"path":"packages/owner/demo.json"}]}`
	formTestTruncated          = `{"truncated":true,"tree":[]}`
	formTestIssues             = "/issues?state=open&per_page=10&page=1"
	formTestSecond             = "/issues?state=open&per_page=10&page=2"
	formTestFiles              = "/pulls/33/files?per_page=10&page=1"
	formTestMoreFiles          = "/pulls/33/files?per_page=10&page=2"
	formTestNext               = `<https://example.invalid/ignored>; rel="next"`
	formTestUnrelated          = `[{"number":32,"title":"[收录] demo","body":"### GitHub 仓库地址\n\nhttps://github.com/owner/demo2\n\n### 应用简介\n\nhttps://github.com/owner/demo"}]`
	formTestDuplicate          = `[{"number":31,"title":"[收录] 示例","body":"### GitHub 仓库地址\r\n\r\nhttps://github.com/OWNER/Demo/\r\n\r\n### 建议分类\r\n\r\n_No response_"}]`
	formTestPR                 = `[{"number":33,"title":"Manual submission","pull_request":{}}]`
	formTestUnrelatedFile      = `[{"filename":"README.md"}]`
	formTestMatchingFile       = `[{"filename":"packages/owner/demo.json"}]`
	formTestInvalid            = "null"
	formTestURL                = "https://github.com/lifei6671/github-downloader-registry/issues/new"
	formTestTitle              = "[收录] owner/demo"
	formTestField              = "https://github.com/owner/demo"
	formTestTemplate           = "submit-app.yml"
	formTestFields             = 3
	formTestRepeated           = `[{"number":31,"title":"[收录] 示例","body":"### GitHub 仓库地址\r\n\r\nhttps://github.com/owner/demo\r\n\r\n### GitHub 仓库地址\r\n\r\nhttps://github.com/owner/second"}]`
	formDescriptionLimit       = 120
	formDescriptionWord        = "图"
	formDescriptionMention     = "by @someone"
	formDescriptionLink        = "见 https://example.com"
	formDescriptionBare        = "前往 WWW.example.com/landing"
	formDescriptionDomain      = "example.com/docs"
	formDescriptionHost        = "参考 example.org"
	formDescriptionPlain       = "支持 Node.js 和 my_file_name"
	formDescriptionStrong      = "**批量下载**"
	formDescriptionStrike      = "~~已停用~~"
	formDescriptionControl     = "展示\u202e文本"
	formDescriptionHeading     = "### GitHub 仓库地址"
	formDescriptionEmphasis    = "_强调_"
	formDescriptionItalic      = "*强调*"
	formMixedCase              = `[{"number":31,"title":"[收录] 示例","body":"### GitHub 仓库地址\n\nHTTPS://GitHub.com/Owner/Demo/"}]`
	formLookalike              = `[{"number":31,"title":"[收录] 示例","body":"### GitHub 仓库地址\n\nHTTPS://GitHub.com.evil/Owner/Demo/"}]`
	formDescriptionFramework   = "基于 ASP.NET Core 的工具"
	formDescriptionAI          = "官网 example.ai"
	formDescriptionUK          = "详情见 docs.example.co.uk"
	formDescriptionQuery       = "请访问 example.xyz?ref=tool"
	formDescriptionPort        = "example.cloud:8080"
	formDescriptionHostPath    = "Node.js/docs"
	formDescriptionFence       = "~~~go"
	formDescriptionShortStrike = "~旧版~"
	formDescriptionLine        = "---"
	formDescriptionStars       = "***"
	formDescriptionUnderscores = "___"
	formDescriptionSpacedLine  = "- - -"
	formDescriptionRange       = "适用于 1~3 个项目"
)

func TestMarketSubmissionForm(t *testing.T) {
	for _, tc := range []struct {
		tree, issues, next string
		want               error
	}{
		{formTestTree, formTestUnrelated, emptyString, nil},
		{formTestTree, formTestRepeated, emptyString, nil},
		{formTestListed, emptyString, emptyString, ErrMarketListed},
		{formTestTruncated, emptyString, emptyString, ErrCatalog},
		{formTestTree, formTestDuplicate, emptyString, ErrMarketPending},
		{formTestTree, formMixedCase, emptyString, ErrMarketPending},
		{formTestTree, formLookalike, emptyString, nil},
		{formTestTree, formTestUnrelated, formTestDuplicate, ErrMarketPending},
		{formTestTree, formTestPR, formTestMatchingFile, ErrMarketPending},
		{formTestTree, formTestPR, formTestUnrelatedFile, nil},
		{formTestTree, formTestInvalid, emptyString, ErrCatalog},
		{formTestTree, formTestUnrelated, formTestInvalid, ErrCatalog},
	} {
		reader := CatalogReader{HTTP: doerFunc(func(req *http.Request) (*http.Response, error) {
			if req.Method != http.MethodGet || req.Header.Get(catToken) != emptyString || req.Header.Get(catCookie) != emptyString {
				t.Fatal(req.Method, req.Header)
			}
			var body string
			h := make(http.Header)
			switch req.URL.String() {
			case repositoryAPIBase + ProjectCatalog + marketTreePath:
				body = tc.tree
			case repositoryAPIBase + ProjectCatalog + formTestIssues:
				body = tc.issues
				if tc.next != emptyString && tc.issues != formTestPR {
					h.Set(previewLinkHeader, formTestNext)
				}
			case repositoryAPIBase + ProjectCatalog + formTestFiles:
				body = formTestUnrelatedFile
				h.Set(previewLinkHeader, formTestNext)
			case repositoryAPIBase + ProjectCatalog + formTestMoreFiles, repositoryAPIBase + ProjectCatalog + formTestSecond:
				body = tc.next
			default:
				t.Fatal(req.URL)
			}
			if body == emptyString {
				t.Fatal(req.URL)
			}
			return &http.Response{StatusCode: http.StatusOK, Header: h, Body: io.NopCloser(strings.NewReader(body))}, nil
		})}
		raw, err := reader.MarketSubmission(t.Context(), catRepo, formTestPath, MarketSuggestions{})
		if !errors.Is(err, tc.want) {
			t.Fatal(tc, err)
		}
		if err != nil {
			if raw != emptyString {
				t.Fatal(raw)
			}
			continue
		}
		u, err := url.Parse(raw)
		if err != nil {
			t.Fatal(err)
		}
		q := u.Query()
		u.RawQuery = emptyString
		if u.String() != formTestURL || len(q) != formTestFields || q.Get(marketTitleKey) != formTestTitle || q.Get(marketRepositoryKey) != formTestField || q.Get(marketFormKey) != formTestTemplate {
			t.Fatal(raw)
		}
	}
}

func TestMarketSubmissionDescription(t *testing.T) {
	reader := CatalogReader{HTTP: doerFunc(func(req *http.Request) (*http.Response, error) {
		body := formTestTree
		if strings.HasSuffix(req.URL.String(), formTestIssues) {
			body = formTestUnrelated
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	valid := strings.Repeat(formDescriptionWord, formDescriptionLimit)
	for _, content := range []string{
		valid, formDescriptionPlain, valid + formDescriptionWord, formDescriptionMention,
		formDescriptionLink, formDescriptionBare, formDescriptionDomain, formDescriptionHost,
		formDescriptionStrong, formDescriptionStrike, formDescriptionControl, formDescriptionHeading,
		formDescriptionEmphasis, formDescriptionItalic,
		formDescriptionFramework, formDescriptionAI, formDescriptionUK, formDescriptionQuery,
		formDescriptionPort, formDescriptionHostPath, formDescriptionFence, formDescriptionShortStrike,
		formDescriptionLine, formDescriptionStars, formDescriptionUnderscores,
		formDescriptionSpacedLine, formDescriptionRange,
	} {
		raw, err := reader.MarketSubmission(t.Context(), catRepo, formTestPath, MarketSuggestions{Description: content})
		if err != nil {
			t.Fatal(err)
		}
		u, err := url.Parse(raw)
		if err != nil {
			t.Fatal(err)
		}
		q := u.Query()
		accepted := content == valid || content == formDescriptionPlain || content == formDescriptionFramework || content == formDescriptionRange
		if q.Has(marketDescriptionKey) != accepted || accepted && q.Get(marketDescriptionKey) != content || q.Get(marketRepositoryKey) != formTestField {
			t.Error(content, raw)
		}
	}
}

func TestMarketSubmissionStopsAtPageBudget(t *testing.T) {
	calls := emptyCount
	reader := CatalogReader{HTTP: doerFunc(func(req *http.Request) (*http.Response, error) {
		calls++
		if calls > marketPageBudget {
			t.Fatal(calls)
		}
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{previewLinkHeader: {formTestNext}}, Body: io.NopCloser(strings.NewReader(formTestUnrelated))}, nil
	})}
	if err := reader.checkPending(t.Context(), catRepo, formTestPath); !errors.Is(err, ErrCatalog) || calls != marketPageBudget {
		t.Fatal(calls, err)
	}
}
