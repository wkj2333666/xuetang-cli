package client

import (
	"context"
	"os"
	"path/filepath"
	"strings"

	"github.com/PuerkitoBio/goquery"
	"github.com/wkj2333666/xuetang-cli/internal/model"
	"github.com/wkj2333666/xuetang-cli/internal/parser"
)

const homeworkAPI = "/b/wlxt/kczy/zy/student/"

func (c *Client) GetHomeworkList(ctx context.Context, courseID string) ([]model.Homework, error) {
	out := []model.Homework{}
	for status, endpoint := range []string{"zyListWj", "zyListYjwg", "zyListYpg"} {
		rows, err := c.rows(ctx, homeworkAPI+endpoint, page(courseID))
		if err != nil {
			return nil, err
		}
		for _, r := range rows {
			id := r.str("xszyid")
			h := model.Homework{
				ID:                     id,
				BaseID:                 r.str("zyid"),
				CourseID:               courseID,
				CourseName:             r.text("kcm"),
				Title:                  r.text("bt"),
				Deadline:               r.date("jzsj"),
				LateSubmissionDeadline: r.optionalDate("bjjzsj"),
				URL:                    c.homeworkURL("viewCj", courseID, id),
				SubmitURL:              c.homeworkURL("tijiao", courseID, id),
				CompletionType:         r.integer("zywcfs"),
				SubmissionType:         r.integer("zytjfs"),
				Submitted:              status > 0,
				Graded:                 status == 2,
				IsLateSubmission:       r.flag("sfbj"),
				SubmitTime:             r.optionalDate("scsj"),
				Grade:                  r.number("cj"),
				GradeTime:              r.optionalDate("pysj"),
				GraderName:             r.text("jsm"),
				GradeContent:           r.text("pynr"),
				IsFavorite:             r.flag("sfsc"),
				Comment:                r.text("bznr"),
			}
			if h.Grade != nil {
				h.GradeLevel = parser.GradeLevelFromScore(*h.Grade)
			}
			out = append(out, h)
		}
	}
	err := c.parallel(ctx, len(out), func(i int) error { return c.enrichHomework(ctx, &out[i]) })
	if err != nil {
		return nil, err
	}
	examples, err := c.rows(ctx, homeworkAPI+"yxzylist", page(courseID))
	if err != nil {
		return out, ctx.Err()
	}
	excellent := make([]model.ExcellentHomework, len(examples))
	err = c.parallel(ctx, len(examples), func(i int) error {
		r := examples[i]
		id := r.str("xszyid")
		h := model.Homework{BaseID: r.str("zyid"), URL: c.homeworkURL("viewYxzy", courseID, id)}
		// Excellent work is supplemental. Its detail page may have separate permissions.
		_ = c.enrichHomework(ctx, &h)
		authorID, authorName, _ := strings.Cut(r.str("cy"), " ")
		excellent[i] = model.ExcellentHomework{
			ID:                  id,
			BaseID:              h.BaseID,
			URL:                 h.URL,
			Title:               r.text("bt"),
			CompletionType:      r.integer("zywcfs"),
			AuthorID:            authorID,
			AuthorName:          strings.TrimSpace(authorName),
			AuthorAnonymous:     r.flag("sfzm"),
			Description:         h.Description,
			DescriptionHTML:     h.DescriptionHTML,
			AnswerContent:       h.AnswerContent,
			AnswerContentHTML:   h.AnswerContentHTML,
			SubmittedContent:    h.SubmittedContent,
			SubmittedHTML:       h.SubmittedHTML,
			Attachment:          h.Attachment,
			AnswerAttachment:    h.AnswerAttachment,
			SubmittedAttachment: h.SubmittedAttachment,
			GradeAttachment:     h.GradeAttachment,
		}
		return nil
	})
	byBase := map[string][]model.ExcellentHomework{}
	for _, e := range excellent {
		byBase[e.BaseID] = append(byBase[e.BaseID], e)
	}
	for i := range out {
		out[i].ExcellentHomeworks = byBase[out[i].BaseID]
	}
	return out, err
}

func (c *Client) homeworkURL(action, courseID, id string) string {
	return withQuery(c.opts.LearnBaseURL+"/f/wlxt/kczy/zy/student/"+action, "wlkcid", courseID, "xszyid", id)
}

func innerHTML(s *goquery.Selection) string {
	v, _ := s.Html()
	return strings.TrimSpace(v)
}

func (c *Client) enrichHomework(ctx context.Context, h *model.Homework) error {
	doc, err := c.document(ctx, h.URL)
	if err != nil {
		return err
	}
	content := doc.Find("div.list.calendar.clearfix > div.fl.right > div.c55")
	description := innerHTML(content.Eq(0))
	answer := innerHTML(content.Eq(1))
	submitted := innerHTML(doc.Find("div.boxbox").Eq(1).Find("div.right").Eq(2))
	h.AnswerContent, h.AnswerContentHTML = parser.HTMLToText(answer), c.raw(answer)
	h.SubmittedContent, h.SubmittedHTML = parser.HTMLToText(submitted), c.raw(submitted)
	slots := doc.Find("div.list.fujian.clearfix")
	for i, dst := range []**model.RemoteFile{&h.Attachment, &h.AnswerAttachment, &h.SubmittedAttachment, &h.GradeAttachment} {
		slot := slots.Eq(i)
		link := slot.Find(".ftitle > a, .fl > a").First()
		if link.Length() == 0 {
			link = slot.Find("a[href]").First()
		}
		*dst = c.attachment(slot, link, "", "kczy", model.CourseTypeStudent)
	}
	value, err := c.readJSON(ctx, homeworkAPI+"detail", form(map[string]string{"id": h.BaseID}))
	if err != nil {
		return err
	}
	detail := asRow(value)
	if detail.str("result") != "success" {
		return invalidResponse()
	}
	if full := detail.text("msg"); full != "" {
		description = full
	}
	h.Description, h.DescriptionHTML = parser.HTMLToText(description), c.raw(description)
	return nil
}

func (c *Client) GetHomeworkListTA(ctx context.Context, courseID string) ([]model.HomeworkTA, error) {
	rows, err := c.rows(ctx, "/b/wlxt/kczy/zy/teacher/pageList", page(courseID))
	if err != nil {
		return nil, err
	}
	out := make([]model.HomeworkTA, len(rows))
	for i, r := range rows {
		id := r.str("zyid")
		html := parser.DecodeBase64HTML(r.str("nr"))
		out[i] = model.HomeworkTA{
			ID:                     id,
			CourseID:               courseID,
			CourseName:             r.text("kcm"),
			Index:                  r.integer("wz"),
			Title:                  r.text("bt"),
			Description:            parser.HTMLToText(html),
			DescriptionHTML:        c.raw(html),
			PublisherID:            r.str("fbr"),
			PublishTime:            r.date("fbsj"),
			StartTime:              r.date("kssj"),
			Deadline:               r.date("jzsj"),
			LateSubmissionDeadline: r.optionalDate("bjjzsj"),
			URL:                    withQuery(c.opts.LearnBaseURL+"/f/wlxt/kczy/xszy/teacher/beforePageList", "zyid", id, "wlkcid", courseID),
			CompletionType:         r.integer("zywcfs"),
			SubmissionType:         r.integer("zytjfs"),
			GradedCount:            r.integer("ypys"),
			SubmittedCount:         r.integer("yjs"),
			UnsubmittedCount:       r.integer("wjs"),
		}
	}
	return out, nil
}

type HomeworkSubmitRequest struct {
	HomeworkID       string
	Content          string
	AttachmentPath   string
	AttachmentName   string
	AttachmentBytes  []byte
	RemoveAttachment bool
}

func (c *Client) SubmitHomework(ctx context.Context, req HomeworkSubmitRequest) error {
	if strings.TrimSpace(req.HomeworkID) == "" {
		return model.NewAppError(model.ErrInvalidArgs, "missing homework ID")
	}
	fields := map[string]string{"xszyid": req.HomeworkID, "zynr": req.Content, "isDeleted": "0"}
	if req.RemoveAttachment {
		fields["isDeleted"] = "1"
	}
	name, data := req.AttachmentName, req.AttachmentBytes
	if req.AttachmentPath != "" {
		var err error
		data, err = os.ReadFile(req.AttachmentPath)
		if err != nil {
			return err
		}
		if name == "" {
			name = filepath.Base(req.AttachmentPath)
		}
	}
	if name == "" && data == nil {
		fields["fileupload"] = "undefined"
	} else {
		name = parser.SanitizeFilename(name)
	}
	return c.mutate(ctx, homeworkAPI+"tjzy", multipartForm(fields, name, data))
}
