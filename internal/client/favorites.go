package client

import (
	"context"

	"github.com/wkj2333666/xuetang-cli/internal/model"
	"github.com/wkj2333666/xuetang-cli/internal/parser"
)

const (
	favoritesAPI = "/b/xt/wlkc_xsscb/student/"
	commentsAPI  = "/b/wlxt/xt/wlkc_xsbjb/"
)

var contentCodes = map[model.ContentType]string{
	model.ContentNotification: "KCGG", model.ContentFile: "KCKJ", model.ContentHomework: "KCZY",
	model.ContentDiscussion: "KCTL", model.ContentQuestion: "KCDY", model.ContentQuestionnaire: "KCWJ",
}

func contentType(code string) model.ContentType {
	for kind, c := range contentCodes {
		if c == code {
			return kind
		}
	}
	return ""
}

func (c *Client) items(ctx context.Context, path, courseID string, kind model.ContentType) ([]row, error) {
	code := contentCodes[kind]
	if kind == "" {
		code = "ALL"
	}
	if code == "" {
		return nil, model.NewAppError(model.ErrInvalidArgs, "unsupported content type")
	}
	return c.rows(ctx, path+"?ywlx="+code, page(courseID))
}

func (c *Client) GetFavorites(ctx context.Context, courseID string, kind model.ContentType) ([]model.FavoriteItem, error) {
	rows, err := c.items(ctx, favoritesAPI+"pageList", courseID, kind)
	if err != nil {
		return nil, err
	}
	out := []model.FavoriteItem{}
	for _, r := range rows {
		t := contentType(r.str("ywlx"))
		if t == "" {
			continue
		}
		when := r.date("ywsj")
		if t == model.ContentDiscussion || t == model.ContentQuestion {
			when = r.date("tlsj", "ywsj")
		}
		out = append(out, model.FavoriteItem{
			ID:         r.str("ywid"),
			ItemID:     r.str("id"),
			Type:       t,
			Title:      r.text("ywbt"),
			Time:       when,
			State:      r.str("ywzt"),
			Extra:      r.text("ywbz"),
			SemesterID: r.str("xnxq"),
			CourseID:   r.str("wlkcid"),
			Pinned:     r.flag("sfzd"),
			PinnedTime: r.optionalDate("zdsj"),
			Comment:    r.text("bznr"),
			AddedTime:  r.date("scsj"),
		})
	}
	return out, nil
}

func (c *Client) AddFavorite(ctx context.Context, kind model.ContentType, id string) error {
	if contentCodes[kind] == "" {
		return model.NewAppError(model.ErrInvalidArgs, "unsupported content type")
	}
	return c.mutate(ctx, withQuery(favoritesAPI+"add", "ywid", id, "ywlx", contentCodes[kind]), nil)
}

func (c *Client) RemoveFavorite(ctx context.Context, id string) error {
	return c.mutate(ctx, withQuery(favoritesAPI+"delete", "ywid", id), nil)
}

func (c *Client) PinFavorite(ctx context.Context, id string) error {
	return c.mutate(ctx, favoritesAPI+"addZd", form(map[string]string{"ywid": id}))
}

func (c *Client) UnpinFavorite(ctx context.Context, id string) error {
	return c.mutate(ctx, favoritesAPI+"delZd", form(map[string]string{"ywid": id}))
}

func (c *Client) GetComments(ctx context.Context, courseID string, kind model.ContentType) ([]model.CommentItem, error) {
	rows, err := c.items(ctx, commentsAPI+"student/pageList", courseID, kind)
	if err != nil {
		return nil, err
	}
	out := []model.CommentItem{}
	for _, r := range rows {
		t := contentType(r.str("ywlx"))
		if t == "" {
			continue
		}
		html := r.text("bznrstring", "bznr")
		content := r.text("bt")
		if content == "" {
			content = parser.HTMLToText(html)
		}
		out = append(out, model.CommentItem{
			ID:          r.str("ywid"),
			ItemID:      r.str("id"),
			Type:        t,
			Title:       r.text("ywbt"),
			Content:     content,
			ContentHTML: c.raw(html),
			SemesterID:  r.str("xnxq"),
			CourseID:    r.str("wlkcid"),
			CommentTime: r.date("cjsj"),
		})
	}
	return out, nil
}

func (c *Client) SetComment(ctx context.Context, kind model.ContentType, id, content string) error {
	if contentCodes[kind] == "" {
		return model.NewAppError(model.ErrInvalidArgs, "unsupported content type")
	}
	return c.mutate(ctx, commentsAPI+"add", form(map[string]string{"ywlx": contentCodes[kind], "ywid": id, "bznr": content}))
}
