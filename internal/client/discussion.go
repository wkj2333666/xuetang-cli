package client

import (
	"context"

	"github.com/wkj2333666/xuetang-cli/internal/model"
	"github.com/wkj2333666/xuetang-cli/internal/parser"
)

func (c *Client) GetDiscussionList(ctx context.Context, courseID string, role model.CourseType) ([]model.Discussion, error) {
	rows, err := c.rows(ctx, withQuery("/b/wlxt/bbs/bbs_tltb/"+string(role)+"/kctlList", "wlkcid", courseID, "size", "200"), nil)
	if err != nil {
		return nil, err
	}
	out := make([]model.Discussion, len(rows))
	for i, r := range rows {
		out[i] = model.Discussion{
			ID:              r.str("id"),
			CourseID:        courseID,
			CourseName:      r.text("kcm"),
			BoardID:         r.str("bqid"),
			Title:           r.text("bt"),
			PublisherName:   r.text("fbrxm"),
			PublishTime:     r.date("fbsj"),
			LastReplierName: r.text("zhhfrxm"),
			LastReplyTime:   r.date("zhhfsj"),
			VisitCount:      r.integer("djs"),
			ReplyCount:      r.integer("hfcs"),
			IsFavorite:      r.flag("sfsc"),
			Comment:         r.text("bznr"),
			URL:             withQuery(c.opts.LearnBaseURL+"/f/wlxt/bbs/bbs_tltb/"+string(role)+"/viewTlById", "wlkcid", courseID, "id", r.str("id"), "tabbh", "1", "bqid", r.str("bqid")),
		}
	}
	return out, nil
}

func (c *Client) GetDiscussionBoardList(ctx context.Context, courseID string, role model.CourseType) ([]model.DiscussionBoard, error) {
	rows, err := c.rows(ctx, withQuery("/b/wlxt/bbs/bbs_bqb/"+string(role)+"/bqListByWlkcid", "wlkcid", courseID), form(map[string]string{"wlkcid": courseID}))
	if err != nil {
		return nil, err
	}
	out := make([]model.DiscussionBoard, len(rows))
	for i, r := range rows {
		out[i] = model.DiscussionBoard{BoardID: r.str("bqid"), Title: r.text("title")}
	}
	return out, nil
}

func (c *Client) GetAnsweredQuestionList(ctx context.Context, courseID string, role model.CourseType) ([]model.Question, error) {
	rows, err := c.rows(ctx, withQuery("/b/wlxt/bbs/bbs_tltb/"+string(role)+"/kcdyList", "wlkcid", courseID, "size", "200"), nil)
	if err != nil {
		return nil, err
	}
	path := "/f/wlxt/bbs/bbs_kcdy/student/viewDyById"
	if role == model.CourseTypeTeacher {
		path = "/f/wlxt/bbs/bbs_kcdy/teacher/beforeEditDy"
	}
	out := make([]model.Question, len(rows))
	for i, r := range rows {
		html := parser.DecodeBase64HTML(r.str("wtnr"))
		out[i] = model.Question{
			ID:              r.str("id"),
			CourseID:        courseID,
			CourseName:      r.text("kcm"),
			Title:           r.text("bt"),
			Question:        parser.HTMLToText(html),
			QuestionHTML:    c.raw(html),
			PublisherName:   r.text("fbrxm"),
			PublishTime:     r.date("fbsj"),
			LastReplierName: r.text("zhhfrxm"),
			LastReplyTime:   r.date("zhhfsj"),
			VisitCount:      r.integer("djs"),
			ReplyCount:      r.integer("hfcs"),
			IsFavorite:      r.flag("sfsc"),
			Comment:         r.text("bznr"),
			URL:             withQuery(c.opts.LearnBaseURL+path, "wlkcid", courseID, "id", r.str("id")),
		}
	}
	return out, nil
}

const surveyAPI = "/b/wlxt/kcwj/wlkc_wjb/student/"

func (c *Client) GetQuestionnaireList(ctx context.Context, courseID string, ongoingOnly bool) ([]model.Questionnaire, error) {
	endpoints := []string{"pageListWks"}
	if !ongoingOnly {
		endpoints = append(endpoints, "pageListYjs")
	}
	out := []model.Questionnaire{}
	for _, endpoint := range endpoints {
		rows, err := c.rows(ctx, surveyAPI+endpoint, page(courseID))
		if err != nil {
			return nil, err
		}
		for _, r := range rows {
			kind := "wj"
			switch r.str("wjlx") {
			case "投票", "tp":
				kind = "tp"
			case "填表", "tb":
				kind = "tb"
			}
			id := r.str("wjid")
			out = append(out, model.Questionnaire{
				ID:           id,
				CourseID:     courseID,
				CourseName:   r.text("kcm"),
				Type:         kind,
				Title:        r.text("wjbt"),
				StartTime:    r.date("kssj"),
				EndTime:      r.date("jssj"),
				UploadTime:   r.date("scsj"),
				UploaderID:   r.str("scr"),
				UploaderName: r.text("scrxm"),
				SubmitTime:   r.optionalDate("tjsj"),
				IsFavorite:   r.flag("sfsc"),
				Comment:      r.text("bznr"),
				URL:          withQuery(c.opts.LearnBaseURL+"/f/wlxt/kcwj/wlkc_wjb/student/beforeAdd", "wlkcid", courseID, "wjid", id, "wjlx", kind, "jswj", "no"),
			})
		}
	}
	err := c.parallel(ctx, len(out), func(i int) error {
		rows, err := c.rows(ctx, surveyAPI+"getWjnr", form(map[string]string{"wlkcid": courseID, "wjid": out[i].ID}))
		if err != nil {
			return err
		}
		for _, r := range rows {
			d := model.QuestionnaireDetail{
				ID:       r.str("wtid"),
				Index:    r.integer("wtbh"),
				Type:     r.str("type"),
				Required: r.flag("require"),
				Title:    r.text("wtbt"),
				Score:    r.number("wtfz"),
			}
			options, _ := r["list"].([]any)
			for _, item := range options {
				o := asRow(item)
				d.Options = append(d.Options, model.QuestionnaireOption{ID: o.str("xxid"), Index: o.integer("xxbh"), Title: o.text("xxbt")})
			}
			out[i].Detail = append(out[i].Detail, d)
		}
		return nil
	})
	return out, err
}
