package cli

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/wkj2333666/xuetang-cli/internal/model"
)

type overviewOptions struct {
	Course          string
	Days            int
	Unread, Pending bool
}

func (a *app) overview() {
	var o overviewOptions
	cmd := a.add(a.root, "overview", "Summarize deadlines, notices, files and questionnaires", func(ctx context.Context, _ []string) (any, error) {
		if o.Days < 0 {
			return nil, invalid("--days cannot be negative")
		}
		return a.report(ctx, o)
	})
	cmd.Aliases = []string{"todo"}
	courseFlag(cmd, &o.Course)
	cmd.Flags().IntVar(&o.Days, "days", 0, "Include overdue work and deadlines within N days (0 for all)")
	cmd.Flags().BoolVar(&o.Unread, "unread-only", true, "Only include unread notices")
	cmd.Flags().BoolVar(&o.Pending, "unsubmitted-only", true, "Only include unsubmitted homework")
}

func (a *app) report(ctx context.Context, o overviewOptions) (model.OverviewReport, error) {
	report := model.OverviewReport{
		PendingHomeworks: []model.OverviewHomeworkItem{}, UnreadNotices: []model.Notification{},
		NewFiles: []model.CourseFile{}, OngoingQuestionnaires: []model.Questionnaire{},
	}
	cache := !a.noCache && a.ttl > 0
	// Include the session identity without exposing it in filenames. An
	// empty session must never retrieve an earlier account's cached data.
	semester := a.semester
	key := func(token string) string {
		b, _ := json.Marshal([]any{a.learnURL, a.idURL, a.role, a.lang, semester, a.raw, a.ttl, o, token})
		return fmt.Sprintf("overview-%x", sha256.Sum256(b))
	}
	if cache {
		session, err := a.store.LoadSession(a.profile)
		if err != nil {
			return report, err
		}
		if session.CSRFToken != "" {
			var cached model.OverviewReport
			if ok, _ := a.store.CacheGet(a.profile, key(session.CSRFToken), &cached); ok {
				filterReport(&cached, o, time.Now())
				return cached, nil
			}
		}
	}
	courses, err := a.selected(ctx, o.Course)
	if err != nil {
		return report, err
	}
	report.Semester, report.CourseCount = a.semester, len(courses)

	// Each job owns one slice and one error slot. Merge in course order.
	type result struct {
		hw      []model.Homework
		notices []model.Notification
		files   []model.CourseFile
		surveys []model.Questionnaire
		errs    [4]error
	}
	rows := make([]result, len(courses))
	jobs := make(chan int)
	var wg sync.WaitGroup
	for range min(6, len(rows)*4) {
		wg.Go(func() {
			for job := range jobs {
				i, k := job/4, job%4
				r, id := &rows[i], courses[i].ID
				switch k {
				case 0:
					r.hw, r.errs[k] = a.api.GetHomeworkList(ctx, id)
				case 1:
					r.notices, r.errs[k] = a.api.GetNotificationList(ctx, id, a.courseRole(), false)
				case 2:
					r.files, r.errs[k] = a.api.GetFileList(ctx, id, a.courseRole())
				case 3:
					r.surveys, r.errs[k] = a.api.GetQuestionnaireList(ctx, id, true)
				}
			}
		})
	}
	for job := 0; job < len(rows)*4 && ctx.Err() == nil; job++ {
		jobs <- job
	}
	close(jobs)
	wg.Wait()
	if ctx.Err() != nil {
		return report, ctx.Err()
	}
	names := []string{"homework", "notices", "files", "questionnaires"}
	for i, row := range rows {
		course := courses[i]
		for k, e := range row.errs {
			if e != nil {
				report.Warnings = append(report.Warnings, fmt.Sprintf("%s %s: %s", course.ID, names[k], operationError(e).Message))
			}
		}
		for _, h := range row.hw {
			if !o.Pending || !h.Submitted {
				h.CourseName = first(h.CourseName, course.Name)
				report.PendingHomeworks = append(report.PendingHomeworks, model.OverviewHomeworkItem{Homework: h})
			}
		}
		for _, n := range row.notices {
			if !o.Unread || !n.HasRead {
				n.CourseName = first(n.CourseName, course.Name)
				report.UnreadNotices = append(report.UnreadNotices, n)
			}
		}
		for _, f := range row.files {
			if f.IsNew {
				f.CourseName = first(f.CourseName, course.Name)
				report.NewFiles = append(report.NewFiles, f)
			}
		}
		for _, s := range row.surveys {
			s.CourseName = first(s.CourseName, course.Name)
			report.OngoingQuestionnaires = append(report.OngoingQuestionnaires, s)
		}
	}
	if cache && len(report.Warnings) == 0 {
		_ = a.store.CacheSet(a.profile, key(a.auth.CSRFToken()), report, a.ttl)
	}
	filterReport(&report, o, time.Now())
	return report, nil
}

func ongoing(q model.Questionnaire, now time.Time) bool {
	return q.SubmitTime == nil && !now.Before(q.StartTime) && (q.EndTime.IsZero() || now.Before(q.EndTime))
}

// Recompute time-sensitive fields on cache hits too.
func filterReport(r *model.OverviewReport, o overviewOptions, now time.Time) {
	r.OngoingQuestionnaires = slices.DeleteFunc(r.OngoingQuestionnaires, func(q model.Questionnaire) bool { return !ongoing(q, now) })
	limit := now.AddDate(0, 0, o.Days)
	r.PendingHomeworks = slices.DeleteFunc(r.PendingHomeworks, func(h model.OverviewHomeworkItem) bool { return o.Days > 0 && h.Deadline.After(limit) })
	slices.SortStableFunc(r.PendingHomeworks, func(x, y model.OverviewHomeworkItem) int { return x.Deadline.Compare(y.Deadline) })
	for i := range r.PendingHomeworks {
		h := &r.PendingHomeworks[i]
		d := h.Deadline.Sub(now)
		h.TimeRemaining = remaining(d)
		switch {
		case h.Deadline.IsZero():
			h.Urgency, h.TimeRemaining = "upcoming", "no deadline"
		case d < 0:
			h.Urgency = "overdue"
			h.TimeRemaining += " overdue"
		case d <= 24*time.Hour:
			h.Urgency = "critical"
		case d <= 72*time.Hour:
			h.Urgency = "soon"
		default:
			h.Urgency = "upcoming"
		}
	}
}

func remaining(d time.Duration) string {
	minutes := int64(d.Abs().Minutes())
	switch {
	case minutes < 1:
		return "<1m"
	case minutes < 60:
		return fmt.Sprintf("%dm", minutes)
	case minutes < 24*60:
		return fmt.Sprintf("%dh %dm", minutes/60, minutes%60)
	default:
		return fmt.Sprintf("%dd %dh", minutes/(24*60), minutes/60%24)
	}
}
