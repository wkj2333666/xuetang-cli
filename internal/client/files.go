package client

import (
	"context"
	"net/url"
	"strconv"
	"strings"

	"github.com/PuerkitoBio/goquery"
	"github.com/wkj2333666/xuetang-cli/internal/model"
	"github.com/wkj2333666/xuetang-cli/internal/parser"
)

func (c *Client) preview(id, mk string, role model.CourseType) string {
	if id == "" {
		return ""
	}
	mode := "first"
	if c.opts.PreviewFirstPage != nil && !*c.opts.PreviewFirstPage {
		mode = "all"
	}
	return withQuery(c.opts.LearnBaseURL+"/f/wlxt/kc/wj_wjb/"+string(role)+"/beforePlay", "wjid", id, "mk", "mk_"+mk, "browser", "-1", "sfgk", "0", "pageType", mode)
}

func (c *Client) attachment(scope, link *goquery.Selection, name, mk string, role model.CourseType) *model.RemoteFile {
	path := link.AttrOr("href", "")
	if path == "" {
		return nil
	}
	base, err := url.Parse(c.opts.LearnBaseURL)
	if err != nil {
		return nil
	}
	u, err := base.Parse(path)
	if err != nil {
		return nil
	}
	q := u.Query()
	id := q.Get("wjid")
	if id == "" {
		id = q.Get("fileId")
	}
	if nested := q.Get("downloadUrl"); nested != "" {
		u, err = base.Parse(nested)
		if err != nil {
			return nil
		}
		if id == "" {
			id = u.Query().Get("wjid")
		}
	}
	if name == "" {
		name = strings.TrimSpace(link.Text())
	}
	size := strings.TrimSpace(scope.Find("span[class^=color], .size").First().Text())
	return &model.RemoteFile{
		ID:          id,
		Name:        name,
		Size:        size,
		DownloadURL: u.String(),
		PreviewURL:  c.preview(id, mk, role),
	}
}

func (c *Client) GetNotificationList(ctx context.Context, courseID string, role model.CourseType, includeExpired bool) ([]model.Notification, error) {
	prefix, view, field := "student/pageListXsby", "student/beforeViewXs", "fjmc"
	if role == model.CourseTypeTeacher {
		prefix, view, field = "teacher/pageListby", "teacher/beforeViewJs", "fjbt"
	}
	suffixes := []string{"Wgq"}
	if includeExpired {
		suffixes = append(suffixes, "Ygq")
	}
	var notices []row
	for _, suffix := range suffixes {
		rows, err := c.rows(ctx, "/b/wlxt/kcgg/wlkc_ggb/"+prefix+suffix, page(courseID))
		if err != nil {
			return nil, err
		}
		notices = append(notices, rows...)
	}
	out := make([]model.Notification, len(notices))
	err := c.parallel(ctx, len(out), func(i int) error {
		r := notices[i]
		html := parser.DecodeBase64HTML(r.str("ggnr"))
		id := r.str("ggid")
		n := model.Notification{
			ID:              id,
			CourseID:        courseID,
			CourseName:      r.text("kcm"),
			Title:           r.text("bt"),
			Content:         parser.HTMLToText(html),
			ContentHTML:     c.raw(html),
			URL:             withQuery(c.opts.LearnBaseURL+"/f/wlxt/kcgg/wlkc_ggb/"+view, "wlkcid", courseID, "id", id),
			HasRead:         r.flag("sfyd"),
			MarkedImportant: r.flag("sfqd"),
			Publisher:       r.text("fbrxm"),
			PublishTime:     r.date("fbsj", "fbsjStr"),
			ExpireTime:      r.optionalDate("jzsj"),
			IsFavorite:      r.flag("sfsc"),
			Comment:         r.text("bznr"),
		}
		if name := r.text(field); name != "" {
			doc, err := c.document(ctx, n.URL)
			if err != nil {
				return err
			}
			link := doc.Find(".ml-10")
			if role == model.CourseTypeTeacher {
				link = doc.Find("#wjid")
			}
			n.Attachment = c.attachment(doc.Find("#attachment"), link.First(), name, "kcgg", role)
		}
		out[i] = n
		return nil
	})
	return out, err
}

func (c *Client) GetFileCategoryList(ctx context.Context, courseID string, role model.CourseType) ([]model.FileCategory, error) {
	rows, err := c.rows(ctx, withQuery("/b/wlxt/kj/wlkc_kjflb/"+string(role)+"/pageList", "wlkcid", courseID), nil)
	if err != nil {
		return nil, err
	}
	out := make([]model.FileCategory, len(rows))
	for i, r := range rows {
		out[i] = model.FileCategory{ID: r.str("kjflid"), Title: r.text("bt"), CreationTime: r.date("czsj")}
	}
	return out, nil
}

func (c *Client) courseFile(r row, courseID string, role model.CourseType, category *model.FileCategory) model.CourseFile {
	id := r.str("wjid")
	rawSize, _ := strconv.ParseInt(r.str("wjdx"), 10, 64)
	size := r.str("fileSize")
	if size == "" {
		size = parser.FormatFileSize(rawSize)
	}
	file := model.CourseFile{
		ID:              r.str("kjxxid"),
		CourseID:        courseID,
		CourseName:      r.text("kcm"),
		FileID:          id,
		Category:        category,
		RawSize:         rawSize,
		Size:            size,
		Title:           r.text("bt"),
		Description:     r.text("ms"),
		UploadTime:      r.date("scsj"),
		PublishTime:     r.date("fbsj", "scsj"),
		DownloadURL:     withQuery(c.opts.LearnBaseURL+"/b/wlxt/kj/wlkc_kjxxb/"+string(role)+"/downloadFile", "sfgk", "0", "wjid", id),
		PreviewURL:      c.preview(id, "kcwj", role),
		IsNew:           r.flag("isNew"),
		MarkedImportant: r.flag("sfqd"),
		VisitCount:      r.integer("xsllcs", "llcs"),
		DownloadCount:   r.integer("xzcs"),
		FileType:        r.str("wjlx"),
		Comment:         r.text("bznr"),
	}
	if r["sfsc"] != nil {
		favorite := r.flag("sfsc")
		file.IsFavorite = &favorite
	}
	return file
}

func (c *Client) GetFileList(ctx context.Context, courseID string, role model.CourseType) ([]model.CourseFile, error) {
	path := "/b/wlxt/kj/wlkc_kjxxb/student/kjxxbByWlkcidAndSizeForStudent"
	if role == model.CourseTypeTeacher {
		path = "/b/wlxt/kj/v_kjxxb_wjwjb/teacher/queryByWlkcid"
	}
	rows, err := c.rows(ctx, withQuery(path, "wlkcid", courseID, "size", "200"), nil)
	if err != nil {
		return nil, err
	}
	categories, err := c.GetFileCategoryList(ctx, courseID, role)
	if err != nil {
		return nil, err
	}
	byID := map[string]*model.FileCategory{}
	for i := range categories {
		byID[categories[i].ID] = &categories[i]
	}
	out := make([]model.CourseFile, len(rows))
	for i, r := range rows {
		out[i] = c.courseFile(r, courseID, role, byID[r.str("kjflid")])
	}
	return out, nil
}

func (c *Client) GetFileListByCategory(ctx context.Context, courseID, categoryID string, role model.CourseType) ([]model.CourseFile, error) {
	path := "/b/wlxt/kj/wlkc_kjxxb/student/kjxxb/" + url.PathEscape(courseID) + "/" + url.PathEscape(categoryID)
	var body bodyFactory
	if role == model.CourseTypeTeacher {
		path = "/b/wlxt/kj/v_kjxxb_wjwjb/teacher/pageList"
		body = page(courseID, categoryID)
	}
	items, err := c.list(ctx, path, body)
	if err != nil {
		return nil, err
	}
	fields := []string{"kjxxid", "bt", "sfqd", "", "", "ms", "scsj", "wjid", "isNew", "wjdx", "fbsj", "sfsc", "", "wjlx", "bznr"}
	out := make([]model.CourseFile, len(items))
	for i, item := range items {
		r := asRow(item)
		if tuple, ok := item.([]any); ok && len(tuple) >= 8 {
			r = row{}
			for j := range min(len(tuple), len(fields)) {
				if fields[j] != "" {
					r[fields[j]] = tuple[j]
				}
			}
		}
		if r == nil {
			return nil, invalidResponse()
		}
		out[i] = c.courseFile(r, courseID, role, &model.FileCategory{ID: categoryID})
	}
	return out, nil
}
