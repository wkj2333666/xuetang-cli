package client

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"strings"

	"github.com/wkj2333666/xuetang-cli/internal/model"
	"github.com/wkj2333666/xuetang-cli/internal/parser"
)

func (c *Client) GetUserInfo(ctx context.Context, role model.CourseType) (*model.UserInfo, error) {
	doc, err := c.document(ctx, c.opts.LearnBaseURL+"/f/wlxt/index/course/"+string(role)+"/")
	if err != nil {
		return nil, err
	}
	name := strings.TrimSpace(doc.Find("a.user-log").First().Text())
	if name == "" {
		return nil, invalidResponse()
	}
	return &model.UserInfo{
		Name:       name,
		Department: strings.TrimSpace(doc.Find(".fl.up-img-info p:nth-child(2) label").First().Text()),
		Language:   c.language(),
	}, nil
}

func (c *Client) GetSemesterIDList(ctx context.Context, role model.CourseType) ([]string, error) {
	path := "/b/wlxt/kc/v_wlkc_xs_xktjb_coassb/queryxnxq"
	if role == model.CourseTypeTeacher {
		path = "/b/kc/v_wlkc_jsb_jbxxb/queryxnxq"
	}
	items, err := c.list(ctx, path, nil)
	if err != nil {
		return nil, err
	}
	ids := []string{}
	for _, item := range items {
		if s, ok := item.(string); ok && strings.TrimSpace(s) != "" {
			ids = append(ids, strings.TrimSpace(s))
		}
	}
	return ids, nil
}

func (c *Client) GetCurrentSemester(ctx context.Context) (*model.SemesterInfo, error) {
	value, err := c.readJSON(ctx, "/b/kc/zhjw_v_code_xnxq/getCurrentAndNextSemester", nil)
	if err != nil {
		return nil, err
	}
	r := asRow(asRow(value)["result"])
	if r.str("id") == "" {
		return nil, invalidResponse()
	}
	sem := &model.SemesterInfo{ID: r.str("id"), StartDate: r.str("kssj"), EndDate: r.str("jssj")}
	var term int
	_, _ = fmt.Sscanf(r.str("xnxq", "id"), "%d-%d-%d", &sem.StartYear, &sem.EndYear, &term)
	sem.Type = parser.ParseSemesterType(term)
	return sem, nil
}

func (c *Client) GetCourseList(ctx context.Context, semesterID string, role model.CourseType) ([]model.CourseInfo, error) {
	semester := url.PathEscape(semesterID)
	paths := []string{"/b/wlxt/kc/v_wlkc_xs_xkb_kcb_extend/student/loadCourseBySemesterId/" + semester + "/" + string(c.language())}
	if role == model.CourseTypeTeacher {
		base := "/b/kc/v_wlkc_kcb/queryAsorCoCourseList/" + semester + "/"
		paths = []string{base + "0", base + "1"}
	}
	courses := []model.CourseInfo{}
	seen := map[string]bool{}
	for _, path := range paths {
		rows, err := c.rows(ctx, path, nil)
		if err != nil {
			return nil, err
		}
		for _, r := range rows {
			id := r.str("wlkcid")
			if seen[id] {
				continue
			}
			seen[id] = true
			courses = append(courses, model.CourseInfo{
				ID:            id,
				Name:          r.text("zywkcm", "kcm", "ywkcm"),
				ChineseName:   r.text("kcm"),
				EnglishName:   r.text("ywkcm"),
				TeacherName:   r.text("jsm"),
				TeacherNumber: r.str("jsh"),
				CourseNumber:  r.str("kch"),
				CourseIndex:   r.integer("kxh"),
				CourseType:    role,
				URL:           withQuery(c.opts.LearnBaseURL+"/f/wlxt/index/course/"+string(role)+"/course", "wlkcid", id),
			})
		}
	}
	err := c.parallel(ctx, len(courses), func(i int) error {
		items, err := c.list(ctx, withQuery("/b/kc/v_wlkc_xk_sjddb/detail", "id", courses[i].ID), nil)
		if err == nil {
			for _, item := range items {
				if s, ok := item.(string); ok {
					courses[i].TimeAndLocation = append(courses[i].TimeAndLocation, s)
				}
			}
		}
		return nil
	})
	return courses, err
}

func (c *Client) SortCourses(ctx context.Context, courseIDs []string) error {
	type entry struct {
		ID    string `json:"wlkcid"`
		Index int    `json:"xh"`
	}
	order := make([]entry, len(courseIDs))
	for i, id := range courseIDs {
		order[i] = entry{id, i + 1}
	}
	data, _ := json.Marshal(order)
	return c.mutate(ctx, "/b/wlxt/kc/wlkc_kcpxb/addorUpdate", func() (io.Reader, string, error) { return bytes.NewReader(data), "application/json", nil })
}

func (c *Client) GetStudentList(ctx context.Context, courseID string) ([]model.Student, error) {
	rows, err := c.rows(ctx, "/b/wlxt/qz/v_wlkc_qzcyb/xsxx/teacher/pageXsList", page(courseID))
	if err != nil {
		return nil, err
	}
	out := make([]model.Student, len(rows))
	for i, r := range rows {
		out[i] = model.Student{
			StudentID:   r.str("ryh", "xh"),
			RealName:    r.text("xm"),
			Gender:      r.str("xbmc"),
			ClassName:   r.str("bm"),
			StudentType: r.str("xslb"),
			Department:  r.str("dwmc"),
			PhoneNumber: r.str("lxdhsj"),
			Email:       r.str("email2"),
			Nationality: r.str("gbmc"),
		}
	}
	return out, nil
}

func (c *Client) SetLanguage(ctx context.Context, lang model.Language) error {
	code := map[model.Language]string{model.LanguageZH: "zh_CN", model.LanguageEN: "en_US"}[lang]
	if code == "" {
		return model.NewAppError(model.ErrInvalidArgs, "unsupported language")
	}
	resp, err := c.fetchWithToken(ctx, "POST", c.opts.LearnBaseURL+"/f/wlxt/common/language?websiteShowLanguage="+code, nil)
	if err != nil {
		return err
	}
	_ = resp.Body.Close()
	c.mu.Lock()
	defer c.mu.Unlock()
	c.session.SetLanguage(lang)
	return c.session.PersistSession()
}

func ResolveCourse(courses []model.CourseInfo, query string) (model.CourseInfo, error) {
	query = strings.TrimSpace(query)
	var matches []model.CourseInfo
	best := 5
	for _, course := range courses {
		rank := 5
		switch {
		case query == "":
			continue
		case course.ID == query:
			rank = 1
		case course.CourseNumber == query:
			rank = 2
		default:
			for _, name := range []string{course.Name, course.ChineseName, course.EnglishName} {
				if strings.EqualFold(name, query) {
					rank = 3
					break
				}
				if strings.Contains(strings.ToLower(name), strings.ToLower(query)) {
					rank = 4
				}
			}
		}
		if rank == 5 || rank > best {
			continue
		}
		if rank < best {
			matches = nil
			best = rank
		}
		matches = append(matches, course)
	}
	switch len(matches) {
	case 0:
		return model.CourseInfo{}, model.NewAppError(model.ErrNotFound, "no matching course")
	case 1:
		return matches[0], nil
	}
	err := model.NewAppError(model.ErrAmbiguousCourse, "multiple matching courses")
	details := make([]map[string]string, len(matches))
	for i, m := range matches {
		details[i] = map[string]string{"id": m.ID, "name": m.Name, "course_number": m.CourseNumber, "teacher_name": m.TeacherName}
	}
	err.Details = details
	return model.CourseInfo{}, err
}
