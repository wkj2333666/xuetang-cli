package client

import (
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/wkj2333666/xuetang-cli/internal/model"
)

func encoded(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }

func TestNotifications(t *testing.T) {
	mux := http.NewServeMux()
	for _, route := range []struct{ prefix, field, view, attr string }{
		{"student/pageListXsby", "fjmc", "student/beforeViewXs", `class="ml-10"`},
		{"teacher/pageListby", "fjbt", "teacher/beforeViewJs", `id="wjid"`},
	} {
		path := "POST /b/wlxt/kcgg/wlkc_ggb/" + route.prefix
		fixture(t, mux, path+"Wgq", fmt.Sprintf(`{"result":"success","object":{"aaData":[{"ggid":"n","bt":"A &amp; B","ggnr":"%s","sfyd":"是","sfsc":1,"sfqd":"1","fbsjStr":"2024-01-01","jzsj":"2024-02-01","%s":"test.pdf"}]}}`, encoded("<p>A</p><div>B</div>"), route.field), coursePage(t))
		fixture(t, mux, path+"Ygq", `{"result":"success","object":{"resultsList":[{"ggid":"expired"}]}}`, coursePage(t))
		fixture(t, mux, "GET /f/wlxt/kcgg/wlkc_ggb/"+route.view, `<div id="attachment"><div class="fl"><a `+route.attr+` href="/get?x=0&amp;wjid=f">test.pdf</a><span class="color1">2K</span></div></div>`, query(t, "wlkcid", "c", "id", "n"))
	}
	c, _ := mock(t, mux)
	for i, role := range []model.CourseType{student, teacher} {
		c.opts.IncludeRawHTML = i == 0
		list, err := c.GetNotificationList(t.Context(), "c", role, i == 1)
		if err != nil || len(list) != i+1 {
			t.Fatal(list, err)
		}
		n := list[0]
		if n.Content != "A\nB" || (n.ContentHTML != "") != (i == 0) || n.Title != "A & B" || !n.HasRead || !n.MarkedImportant || !n.IsFavorite || n.PublishTime.IsZero() || n.ExpireTime == nil {
			t.Error(n)
		}
		if a := n.Attachment; a == nil || a.Name != "test.pdf" || a.ID != "f" || a.Size != "2K" || !strings.HasPrefix(a.DownloadURL, c.opts.LearnBaseURL) || !strings.Contains(a.PreviewURL, "pageType=first") {
			t.Error(a)
		}
	}
}

func TestCourseFiles(t *testing.T) {
	mux := http.NewServeMux()
	fixture(t, mux, "GET /b/wlxt/kj/wlkc_kjflb/{role}/pageList", `{"result":"success","object":{"rows":[{"kjflid":"cat","bt":"Slides","czsj":"2024-01-01"}]}}`, query(t, "wlkcid", "c"))
	const files = `[{"kjxxid":"item","wjid":"file","kjflid":"cat","bt":"Example.pdf","ms":"A &amp; B","wjdx":1024,"isNew":true,"sfqd":1,"scsj":"2024-02-01","xsllcs":3,"xzcs":2,"wjlx":"pdf"}]`
	for _, path := range []string{"student/kjxxbByWlkcidAndSizeForStudent", "teacher/queryByWlkcid"} {
		prefix := "wlkc_kjxxb/"
		obj := `{"resultsList":` + files + `}`
		if strings.HasPrefix(path, "teacher") {
			prefix = "v_kjxxb_wjwjb/"
			obj = files
		}
		fixture(t, mux, "GET /b/wlxt/kj/"+prefix+path, `{"result":"success","object":`+obj+`}`, query(t, "wlkcid", "c", "size", "200"))
	}
	fixture(t, mux, "GET /b/wlxt/kj/wlkc_kjxxb/student/kjxxb/c/cat", `{"result":"success","object":[["item","Example.pdf",1,null,null,"A &amp; B","2024-02-01","file",1,1024,"2024-02-02",true,null,"pdf","note"]]}`)
	fixture(t, mux, "POST /b/wlxt/kj/v_kjxxb_wjwjb/teacher/pageList", `{"result":"success","object":{"aaData":`+files+`}}`, fields(t, "aoData", `[{"name":"wlkcid","value":"c"},{"name":"kjflid","value":"cat"}]`))
	c, _ := mock(t, mux)
	c.opts.PreviewFirstPage = new(false)
	for _, role := range []model.CourseType{student, teacher} {
		list, err := c.GetFileList(t.Context(), "c", role)
		if err != nil || len(list) != 1 || list[0].Category == nil || list[0].Category.Title != "Slides" || list[0].VisitCount != 3 || list[0].DownloadCount != 2 {
			t.Fatal(list, err)
		}
		byCat, err := c.GetFileListByCategory(t.Context(), "c", "cat", role)
		if err != nil || len(byCat) != 1 {
			t.Fatal(byCat, err)
		}
		for _, f := range []model.CourseFile{list[0], byCat[0]} {
			if f.FileID != "file" || f.Size != "1.00K" || !f.MarkedImportant || !f.IsNew || f.Description != "A & B" || f.FileType != "pdf" || f.PublishTime.IsZero() || !strings.Contains(f.DownloadURL, "wjid=file") || !strings.Contains(f.PreviewURL, "pageType=all") {
				t.Error(f)
			}
		}
		if role == student && (byCat[0].IsFavorite == nil || !*byCat[0].IsFavorite || byCat[0].Comment != "note") {
			t.Error(byCat)
		}
	}
}

func TestHomework(t *testing.T) {
	mux := http.NewServeMux()
	for i, endpoint := range []string{"zyListWj", "zyListYjwg", "zyListYpg"} {
		fixture(t, mux, "POST /b/wlxt/kczy/zy/student/"+endpoint, fmt.Sprintf(`{"result":"success","object":{"aaData":[{"xszyid":"h%d","zyid":"b%d","bt":"Task","jzsj":"2024-02-01","bjjzsj":"2024-02-02","sfbj":"是","cj":%s,"pynr":"A &amp; B","sfsc":"是"}]}}`, i, i, []string{"null", "null", "-98"}[i]), coursePage(t))
	}
	fixture(t, mux, "POST /b/wlxt/kczy/zy/student/yxzylist", `{"result":"success","object":{"aaData":[{"xszyid":"ex","zyid":"b2","cy":"synthetic Example","bt":"Example work"}]}}`, coursePage(t))
	html := `<div class="list calendar clearfix"><div class="fl right"><div class="c55">short</div><div class="c55"><p>Answer</p></div></div></div>
 <div class="boxbox"></div><div class="boxbox"><div class="right"></div><div class="right"></div><div class="right"><b>Submitted</b></div></div>`
	for i := range 4 {
		html += fmt.Sprintf(`<div class="list fujian clearfix"><div class="fl"><a href="/wrapper?fileId=f%d&amp;downloadUrl=%%2Freal">example.txt</a><span class="color1">3B</span></div></div>`, i)
	}
	fixture(t, mux, "GET /f/wlxt/kczy/zy/student/viewCj", html, query(t, "wlkcid", "c"))
	fixture(t, mux, "GET /f/wlxt/kczy/zy/student/viewYxzy", html, query(t, "xszyid", "ex"))
	fixture(t, mux, "POST /b/wlxt/kczy/zy/student/detail", `{"result":"success","msg":"&lt;p&gt;Full text&lt;/p&gt;"}`, func(r *http.Request) {
		if !strings.HasPrefix(r.FormValue("id"), "b") {
			t.Error("missing base ID")
		}
	})
	fixture(t, mux, "POST /b/wlxt/kczy/zy/teacher/pageList", `{"result":"success","object":{"aaData":[{"zyid":"b","nr":"`+encoded("<p>Task</p>")+`","ypys":2,"yjs":3,"wjs":4}]}}`, coursePage(t))
	c, _ := mock(t, mux)
	list, err := c.GetHomeworkList(t.Context(), "c")
	if err != nil || len(list) != 3 {
		t.Fatal(list, err)
	}
	for i, h := range list {
		if h.Submitted != (i > 0) || h.Graded != (i == 2) || h.Deadline.IsZero() || h.LateSubmissionDeadline == nil || !h.IsLateSubmission || h.GradeContent != "A & B" || !h.IsFavorite {
			t.Error(h)
		}
		if h.Description != "Full text" || h.DescriptionHTML != "<p>Full text</p>" || h.AnswerContent != "Answer" || h.SubmittedContent != "Submitted" || h.SubmittedHTML != "<b>Submitted</b>" {
			t.Error(h)
		}
		for j, a := range []*model.RemoteFile{h.Attachment, h.AnswerAttachment, h.SubmittedAttachment, h.GradeAttachment} {
			if a == nil || a.ID != fmt.Sprintf("f%d", j) || a.Size != "3B" || a.DownloadURL != c.opts.LearnBaseURL+"/real" {
				t.Error(a)
			}
		}
	}
	if list[0].Grade != nil || list[2].GradeLevel != "A" || len(list[2].ExcellentHomeworks) != 1 || list[2].ExcellentHomeworks[0].AuthorName != "Example" || list[2].ExcellentHomeworks[0].SubmittedContent != "Submitted" {
		t.Error(list)
	}
	ta, err := c.GetHomeworkListTA(t.Context(), "c")
	if err != nil || len(ta) != 1 || ta[0].Description != "Task" || ta[0].GradedCount != 2 || ta[0].SubmittedCount != 3 || ta[0].UnsubmittedCount != 4 {
		t.Error(ta, err)
	}
}

func TestSubmitHomework(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /b/wlxt/kczy/zy/student/tjzy", func(w http.ResponseWriter, r *http.Request) {
		fields(t, "zynr", "text")(r)
		switch r.FormValue("xszyid") {
		case "upload":
			fields(t, "isDeleted", "0")(r)
			f, h, err := r.FormFile("fileupload")
			if err != nil {
				t.Error(err)
				return
			}
			defer f.Close()
			b, _ := io.ReadAll(f)
			if h.Filename != "report.txt" || string(b) != "body" {
				t.Error(h.Filename, string(b))
			}
		case "remove":
			fields(t, "isDeleted", "1", "fileupload", "undefined")(r)
		default:
			io.WriteString(w, `{"result":"failed"}`)
			return
		}
		io.WriteString(w, success)
	})
	c, _ := mock(t, mux)
	for _, req := range []HomeworkSubmitRequest{{HomeworkID: "upload", Content: "text", AttachmentName: "report.txt", AttachmentBytes: []byte("body")}, {HomeworkID: "remove", Content: "text", RemoveAttachment: true}} {
		if err := c.SubmitHomework(t.Context(), req); err != nil {
			t.Fatal(err)
		}
	}
	requireCode(t, c.SubmitHomework(t.Context(), HomeworkSubmitRequest{HomeworkID: "bad", Content: "text"}), model.ErrOperationFailed)
}

func TestDiscussionsAndSurveys(t *testing.T) {
	mux := http.NewServeMux()
	for _, endpoint := range []string{"kctlList", "kcdyList"} {
		fixture(t, mux, "GET /b/wlxt/bbs/bbs_tltb/{role}/"+endpoint, `{"result":"success","object":{"resultsList":[{"id":"q","bt":"Title","bqid":"board","wtnr":"`+encoded("<p>Question</p>")+`","djs":3,"hfcs":2,"sfsc":"是","zhhfsj":"2024-02-01"}]}}`, query(t, "wlkcid", "c", "size", "200"))
	}
	fixture(t, mux, "POST /b/wlxt/bbs/bbs_bqb/{role}/bqListByWlkcid", `[{"bqid":"board","title":"Board"}]`, fields(t, "wlkcid", "c"))
	for _, endpoint := range []string{"pageListWks", "pageListYjs"} {
		fixture(t, mux, "POST /b/wlxt/kcwj/wlkc_wjb/student/"+endpoint, `{"result":"success","object":{"aaData":[{"wjid":"survey","wjlx":"投票","wjbt":"Poll","tjsj":"2024-02-01"}]}}`, coursePage(t))
	}
	fixture(t, mux, "POST /b/wlxt/kcwj/wlkc_wjb/student/getWjnr", `[{"wtid":"q","wtbh":"1","type":"single","require":"是","wtbt":"Select","wtfz":"2.5","list":[{"xxid":"option","xxbh":"1","xxbt":"First"}]}]`, fields(t, "wlkcid", "c", "wjid", "survey"))
	c, _ := mock(t, mux)
	ctx := t.Context()
	for i, role := range []model.CourseType{student, teacher} {
		discussions, err := c.GetDiscussionList(ctx, "c", role)
		if err != nil || len(discussions) != 1 || discussions[0].BoardID != "board" || !discussions[0].IsFavorite || discussions[0].LastReplyTime.IsZero() || discussions[0].ReplyCount != 2 {
			t.Fatal(discussions, err)
		}
		boards, err := c.GetDiscussionBoardList(ctx, "c", role)
		if err != nil || len(boards) != 1 || boards[0].Title != "Board" {
			t.Fatal(boards, err)
		}
		questions, err := c.GetAnsweredQuestionList(ctx, "c", role)
		if err != nil || len(questions) != 1 || questions[0].Question != "Question" || questions[0].QuestionHTML != "<p>Question</p>" || !strings.Contains(questions[0].URL, string(role)) {
			t.Fatal(questions, err)
		}
		surveys, err := c.GetQuestionnaireList(ctx, "c", i == 0)
		if err != nil || len(surveys) != i+1 || surveys[0].Type != "tp" || surveys[0].SubmitTime == nil || len(surveys[0].Detail) != 1 {
			t.Fatal(surveys, err)
		}
		d := surveys[0].Detail[0]
		if !d.Required || d.Score == nil || *d.Score != 2.5 || len(d.Options) != 1 || d.Options[0].Title != "First" {
			t.Error(d)
		}
	}
}

func TestFavoritesAndComments(t *testing.T) {
	mux := http.NewServeMux()
	fixture(t, mux, "POST /b/xt/wlkc_xsscb/student/pageList", `{"result":"success","object":{"aaData":[{"ywid":"q","id":"item","ywlx":"KCTL","sfzd":"是","zdsj":"2024-01-01","tlsj":"2024-01-01","ywbt":"Thread"}]}}`, query(t, "ywlx", "KCTL"), coursePage(t))
	fixture(t, mux, "GET /b/xt/wlkc_xsscb/student/add", success, query(t, "ywlx", "KCDY", "ywid", "a&b"))
	fixture(t, mux, "GET /b/xt/wlkc_xsscb/student/delete", success, query(t, "ywid", "q"))
	for _, op := range []string{"addZd", "delZd"} {
		fixture(t, mux, "POST /b/xt/wlkc_xsscb/student/"+op, success, fields(t, "ywid", "q"))
	}
	fixture(t, mux, "POST /b/wlxt/xt/wlkc_xsbjb/student/pageList", `{"result":"success","object":{"aaData":[{"ywid":"f","id":"item","ywlx":"KCKJ","bt":"Note","bznrstring":"&lt;p&gt;Note&lt;/p&gt;","cjsj":"2024-01-01"}]}}`, query(t, "ywlx", "ALL"), fields(t, "aoData", "[]"))
	fixture(t, mux, "POST /b/wlxt/xt/wlkc_xsbjb/add", success, fields(t, "ywlx", "KCZY", "ywid", "h", "bznr", "note"))
	c, _ := mock(t, mux)
	ctx := t.Context()
	favorites, err := c.GetFavorites(ctx, "c", model.ContentDiscussion)
	if err != nil || len(favorites) != 1 || favorites[0].Time.IsZero() || !favorites[0].Pinned || favorites[0].PinnedTime == nil || favorites[0].ID != "q" || favorites[0].ItemID != "item" {
		t.Fatal(favorites, err)
	}
	comments, err := c.GetComments(ctx, "", "")
	if err != nil || len(comments) != 1 || comments[0].Type != model.ContentFile || comments[0].ContentHTML != "<p>Note</p>" || comments[0].Content != "Note" {
		t.Fatal(comments, err)
	}
	for _, err := range []error{c.AddFavorite(ctx, model.ContentQuestion, "a&b"), c.RemoveFavorite(ctx, "q"), c.PinFavorite(ctx, "q"), c.UnpinFavorite(ctx, "q"), c.SetComment(ctx, model.ContentHomework, "h", "note")} {
		if err != nil {
			t.Error(err)
		}
	}
	for code, kind := range map[string]model.ContentType{"KCGG": model.ContentNotification, "KCKJ": model.ContentFile, "KCZY": model.ContentHomework, "KCTL": model.ContentDiscussion, "KCDY": model.ContentQuestion, "KCWJ": model.ContentQuestionnaire} {
		if contentType(code) != kind {
			t.Error(code)
		}
	}
	requireCode(t, c.AddFavorite(ctx, "bad", "q"), model.ErrInvalidArgs)
}
