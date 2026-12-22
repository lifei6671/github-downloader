package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/lifei6671/github-downloader/internal/catalog"
	"github.com/lifei6671/github-downloader/internal/library"
	"github.com/lifei6671/github-downloader/internal/network"
)

const (
	addUsage           = "add OWNER/REPO_OR_URL [--tree DIR] [--category ID] [--name NAME] [--description TEXT] [--tags TAGS] [--icon-url URL] [--profiles IDS] [--browse] [--yes] [--pr]"
	addTree            = "tree"
	addCategory        = "category"
	addName            = "name"
	addDescription     = "description"
	addTags            = "tags"
	addIcon            = "icon-url"
	addProfiles        = "profiles"
	addBrowse          = "browse"
	addYes             = "yes"
	addPR              = "pr"
	addPRHelp          = "生成官方源预填申请链接，提交 Issue 后由机器人独立验证和创建草稿 PR"
	addIssuePage       = "https://github.com/" + network.ProjectCatalog + "/issues/new?"
	addIssueTitle      = "title"
	addIssueBody       = "body"
	addIssuePrefix     = "[收录] "
	addIssueTemplate   = "### GitHub 仓库地址\n\nhttps://github.com/%s/%s"
	addHandoff         = "请在浏览器确认并提交申请。机器人将独立生成定义，不会上传本地编辑内容。\n%s\n"
	addCurrent         = "."
	addComma           = ","
	addAccept          = "y"
	addEdit            = "e"
	addTreeHelp        = "软件源目录"
	addCategoryHelp    = "分类 ID"
	addNameHelp        = "应用名称"
	addDescriptionHelp = "应用简介"
	addTagsHelp        = "标签，逗号分隔"
	addIconHelp        = "GitHub 图标地址，未指定时自动采集"
	addEditHint        = "回车保留原值。简介、标签和图标输入 - 可清空，清空图标后恢复自动采集。"
	addProfilesHelp    = "保留的模板 ID，逗号分隔"
	addBrowseHelp      = "只收录仓库，不生成下载规则"
	addYesHelp         = "确认写入，跳过交互"
	addBadArgs         = "用法：registry " + addUsage
	addDuplicate       = "仓库已收录：%s"
	addFailed          = "无法生成投稿（%s，%s）。请检查上游仓库和版本附件；只需浏览时可指定 --browse"
	addInvalidIcon     = "图标地址无效，请使用不含凭据、查询参数或片段的 GitHub 仓库图片地址"
	addInvalidChoice   = "分类或模板不在候选列表中：%q"
	addCancelled       = "已取消，未写入投稿"
	addPrompt          = "%s [%q] > "
	addConfirm         = "输入 y 保存、e 编辑信息和模板，其他输入取消 > "
	addSummary         = "\n%s  %q  ID %s\n分类 %q  标签 %q\n简介 %q\n图标 %q\n"
	addProfileLine     = "  %d  %s  %s/%s\n"
	addReviewLine      = "     %q  %q\n"
	addSkipped         = "未覆盖 %q\n"
	addCategoryIndex   = "#"
	addCategoryLine    = "  " + addCategoryIndex + "%d  %s  %q\n"
	addCategoryPrompt  = "选择分类 ID 或 #序号"
	addPick            = "保留的模板序号，逗号分隔"
	addBrowseNotice    = "仅浏览，不包含下载模板"
	addDefaultIcon     = "自动采集"
	addTarget          = "保存到 %s\n"
	addFailure         = "目录在采集过程中发生变化，请重新检查"
	addNeedCategory    = "非交互投稿请指定 --category 分类 ID"
)

type addOptions struct {
	tree, repo, category, name, description, tags, icon, profiles string
	browse, yes, pr                                               bool
}

func parseAdd(args []string, out io.Writer) (addOptions, error) {
	var o addOptions
	f := flag.NewFlagSet(string(addPackage), flag.ContinueOnError)
	f.SetOutput(out)
	f.Usage = func() { fmt.Fprintln(out, addBadArgs); f.PrintDefaults() }
	f.StringVar(&o.tree, addTree, addCurrent, addTreeHelp)
	f.StringVar(&o.category, addCategory, empty, addCategoryHelp)
	f.StringVar(&o.name, addName, empty, addNameHelp)
	f.StringVar(&o.description, addDescription, empty, addDescriptionHelp)
	f.StringVar(&o.tags, addTags, empty, addTagsHelp)
	f.StringVar(&o.icon, addIcon, empty, addIconHelp)
	f.StringVar(&o.profiles, addProfiles, empty, addProfilesHelp)
	f.BoolVar(&o.browse, addBrowse, false, addBrowseHelp)
	f.BoolVar(&o.yes, addYes, false, addYesHelp)
	f.BoolVar(&o.pr, addPR, false, addPRHelp)
	if len(args) > first && !strings.HasPrefix(args[first], dash) {
		o.repo, args = args[first], args[one:]
	}
	if err := f.Parse(args); err != nil {
		return o, err
	}
	if o.repo == empty && f.NArg() == one {
		o.repo = f.Arg(first)
	} else if f.NArg() != first {
		return o, errors.New(addBadArgs)
	}
	if o.repo == empty || o.tree == empty || o.browse && o.profiles != empty {
		return o, errors.New(addBadArgs)
	}
	return o, nil
}

func addCommand(ctx context.Context, args []string, in io.Reader, out io.Writer) (any, error) {
	o, err := parseAdd(args, out)
	if err != nil {
		return nil, err
	}
	tree, err := catalog.ReadTree(o.tree)
	if err != nil {
		return nil, err
	}
	if o.yes && o.category == empty && len(tree.Categories) != first {
		return nil, errors.New(addNeedCategory)
	}
	if o.category != empty && !slices.ContainsFunc(tree.Categories, func(c catalog.Category) bool { return c.ID == o.category }) {
		return nil, fmt.Errorf(addInvalidChoice, o.category)
	}
	req := catalog.DiscoveryInput{Version: catalog.DiscoveryVersion, Mode: catalog.InspectMode, Repositories: []string{o.repo}, Browse: o.browse, Category: o.category}
	svc := network.New(&network.Hosts{}, true)
	defer svc.Close()
	client := &catalog.DiscoveryClient{Reader: svc.NewRegistryReader(os.Getenv(tokenKey)), Now: time.Now, Diagnostics: out}
	fetch, cancel := context.WithTimeout(ctx, catalog.MaxRun)
	report, _, err := tree.Discover(fetch, req, client)
	cancel()
	if err != nil {
		return nil, err
	}
	return confirmAdd(ctx, o, tree, report.Rows[first], in, out)
}

type addPromptIO struct {
	ctx    context.Context
	reader *bufio.Scanner
	out    io.Writer
}

// A terminal read cannot reliably be interrupted by closing stdin on every OS.
// Only one scan is in flight. On cancellation the command exits without
// touching the scanner again, and the input owner releases the blocked read.
func (ui addPromptIO) readLine() (string, error) {
	if err := ui.ctx.Err(); err != nil {
		return empty, err
	}
	scanned := make(chan bool, one)
	go func() { scanned <- ui.reader.Scan() }()
	select {
	case <-ui.ctx.Done():
		return empty, ui.ctx.Err()
	case ok := <-scanned:
		if err := ui.ctx.Err(); err != nil {
			return empty, err
		}
		if !ok {
			return empty, errors.Join(errors.New(addCancelled), ui.reader.Err())
		}
		return strings.TrimSpace(ui.reader.Text()), nil
	}
}

func (ui addPromptIO) ask(label, value string) (string, error) {
	fmt.Fprintf(ui.out, addPrompt, label, value)
	answer, err := ui.readLine()
	if err != nil || answer != empty {
		return answer, err
	}
	return value, nil
}

func (ui addPromptIO) category(categories []catalog.Category, current string) (string, error) {
	if len(categories) == first {
		return empty, nil
	}
	for i, c := range categories {
		fmt.Fprintf(ui.out, addCategoryLine, i+one, c.ID, c.Name)
	}
	for {
		choice, err := ui.ask(addCategoryPrompt, current)
		if err != nil {
			return empty, err
		}
		// A numeric category ID is also the default returned on Enter.
		for _, c := range categories {
			if choice == c.ID {
				return c.ID, nil
			}
		}
		index := strings.TrimPrefix(choice, addCategoryIndex)
		for i, c := range categories {
			if index == strconv.Itoa(i+one) {
				return c.ID, nil
			}
		}
		fmt.Fprintln(ui.out, fmt.Errorf(addInvalidChoice, choice))
	}
}

func splitValues(raw string) []string {
	var result []string
	for value := range strings.SplitSeq(raw, addComma) {
		value = strings.TrimSpace(value)
		if value != empty && !slices.Contains(result, value) {
			result = append(result, value)
		}
	}
	return result
}

func selectProfiles(all []catalog.Profile, choice string) ([]catalog.Profile, error) {
	if choice == empty {
		return all, nil
	}
	ids := splitValues(choice)
	var selected []catalog.Profile
	for i, p := range all {
		if slices.Contains(ids, p.ID) || slices.Contains(ids, strconv.Itoa(i+one)) {
			selected = append(selected, p)
		}
	}
	if len(selected) == first || len(selected) != len(ids) {
		return nil, fmt.Errorf(addInvalidChoice, choice)
	}
	return selected, nil
}

func (ui addPromptIO) edit(p *catalog.Package, tree catalog.Tree, all []catalog.Profile) error {
	fmt.Fprintln(ui.out, addEditHint)
	var err error
	p.Category, err = ui.category(tree.Categories, p.Category)
	if err != nil {
		return err
	}
	tags := strings.Join(p.Tags, addComma)
	for _, field := range []struct {
		label    string
		value    *string
		optional bool
	}{
		{addNameHelp, &p.Name, false}, {addDescriptionHelp, &p.Description, true},
		{addTagsHelp, &tags, true}, {addIconHelp, &p.IconURL, true},
	} {
		answer, err := ui.ask(field.label, *field.value)
		if err != nil {
			return err
		}
		if field.optional && answer == dash {
			answer = empty
		}
		*field.value = answer
	}
	p.Tags = splitValues(tags)
	if len(all) > first {
		var defaults []string
		for i, item := range all {
			fmt.Fprintf(ui.out, addProfileLine, i+one, item.ID, item.OS, item.Arch)
			if slices.ContainsFunc(p.Profiles, func(v catalog.Profile) bool { return v.ID == item.ID }) {
				defaults = append(defaults, strconv.Itoa(i+one))
			}
		}
		for {
			choice, err := ui.ask(addPick, strings.Join(defaults, addComma))
			if err != nil {
				return err
			}
			selected, err := selectProfiles(all, choice)
			if err == nil {
				p.Profiles = selected
				break
			}
			fmt.Fprintln(ui.out, err)
		}
	}
	return nil
}

func (ui addPromptIO) preview(p catalog.Package, row catalog.DiscoveryRow) {
	icon := p.IconURL
	if icon == empty {
		icon = addDefaultIcon
	}
	fmt.Fprintf(ui.out, addSummary, row.Name, p.Name, p.Repository.ID, p.Category, p.Tags, p.Description, icon)
	if len(p.Profiles) == first {
		fmt.Fprintln(ui.out, addBrowseNotice)
	}
	for i, item := range p.Profiles {
		fmt.Fprintf(ui.out, addProfileLine, i+one, item.ID, item.OS, item.Arch)
		for _, v := range row.Reviews {
			if v.ID == item.ID {
				fmt.Fprintf(ui.out, addReviewLine, v.Tag, v.Hits)
			}
		}
	}
	if len(row.Skipped) != first {
		fmt.Fprintf(ui.out, addSkipped, row.Skipped)
	}
	fmt.Fprintf(ui.out, addTarget, p.SubmissionPath())
}

func confirmAdd(ctx context.Context, o addOptions, tree catalog.Tree, row catalog.DiscoveryRow, in io.Reader, out io.Writer) (any, error) {
	if row.Status == catalog.Existing {
		return nil, fmt.Errorf(addDuplicate, row.Name)
	}
	if len(row.Body) == first || (row.Status != catalog.Eligible && row.Status != catalog.Manual) {
		return nil, fmt.Errorf(addFailed, row.Status, row.Reason)
	}
	p, err := catalog.ParsePackage(row.Body)
	if err != nil {
		return nil, err
	}
	if o.name != empty {
		p.Name = o.name
	}
	if o.description != empty {
		p.Description = o.description
	}
	if o.tags != empty {
		p.Tags = splitValues(o.tags)
	}
	p.IconURL = o.icon
	all := p.Profiles
	p.Profiles, err = selectProfiles(all, o.profiles)
	if err != nil {
		return nil, err
	}
	ui := addPromptIO{ctx: ctx, reader: bufio.NewScanner(in), out: out}
	if !o.yes && p.Category == empty {
		p.Category, err = ui.category(tree.Categories, p.Category)
		if err != nil {
			return nil, err
		}
	}
	for {
		// Never echo rejected URLs in a preview or a subsequent edit prompt.
		if p.IconURL != empty {
			if _, err := library.ParseIconURL(p.IconURL); err != nil {
				return nil, errors.New(addInvalidIcon)
			}
		}
		ui.preview(p, row)
		if o.yes {
			break
		}
		fmt.Fprint(out, addConfirm)
		answer, err := ui.readLine()
		if err != nil {
			return nil, err
		}
		switch strings.ToLower(answer) {
		case addAccept:
		case addEdit:
			if err = ui.edit(&p, tree, all); err != nil {
				return nil, err
			}
			continue
		default:
			return nil, errors.New(addCancelled)
		}
		break
	}
	if err := writeSubmission(ctx, o.tree, tree.ID, p); err != nil {
		return nil, err
	}
	result := addResult{Path: p.SubmissionPath(), ID: p.ID, Profiles: len(p.Profiles)}
	if o.pr {
		query := url.Values{}
		query.Set(addIssueTitle, addIssuePrefix+p.Repository.Name)
		query.Set(addIssueBody, fmt.Sprintf(addIssueTemplate, p.Repository.Owner, p.Repository.Name))
		result.Issue = addIssuePage + query.Encode()
		fmt.Fprintf(out, addHandoff, result.Issue)
	}
	return result, nil
}

type addResult struct {
	Path     string `json:"path"`
	ID       string `json:"id"`
	Profiles int    `json:"profiles"`
	Issue    string `json:"issue_url,omitempty"`
}

func writeSubmission(ctx context.Context, root, id string, p catalog.Package) error {
	tree, err := catalog.ReadTree(root)
	if err != nil {
		return err
	}
	if id != tree.ID {
		return errors.New(addFailure)
	}
	for _, existing := range tree.Packages {
		if existing.ID == p.ID || existing.SubmissionPath() == p.SubmissionPath() {
			return fmt.Errorf(addDuplicate, existing.SubmissionPath())
		}
	}
	data, err := p.Submission(tree)
	if err != nil {
		return err
	}
	if _, err = configuredIcons(root, []catalog.Package{p}, nil); err != nil {
		return err
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	name := filepath.FromSlash(p.SubmissionPath())
	dir, err := os.OpenRoot(root)
	if err != nil {
		return err
	}
	defer dir.Close()
	if err = dir.MkdirAll(filepath.Dir(name), discoveryDirMode); err != nil {
		return err
	}
	f, err := dir.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, fileMode)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if err = errors.Join(err, f.Close()); err != nil {
		return errors.Join(err, dir.Remove(name))
	}
	return nil
}
