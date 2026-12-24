package cli

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/wkj2333666/xuetang-cli/internal/client"
	"github.com/wkj2333666/xuetang-cli/internal/model"
)

func (a *app) studentWork(ctx context.Context, id string, _ model.CourseType) ([]model.Homework, error) {
	return a.api.GetHomeworkList(ctx, id)
}

func (a *app) homework() {
	g := group(a.root, "homework", "Inspect and submit assignments", "hw")
	var course, status, part, dir string
	var due time.Duration
	list := a.add(g, "list", "List assignments", func(ctx context.Context, _ []string) (any, error) {
		if due < 0 || !slices.Contains([]string{"all", "pending", "submitted", "graded"}, status) {
			return nil, invalid("expected a non-negative duration and --status pending, submitted, graded or all")
		}
		now := time.Now()
		outside := func(t time.Time) bool { return due > 0 && (t.Before(now) || t.After(now.Add(due))) }
		if a.courseRole() == model.CourseTypeTeacher {
			items, err := collect(ctx, a, course, func(ctx context.Context, id string, _ model.CourseType) ([]model.HomeworkTA, error) {
				return a.api.GetHomeworkListTA(ctx, id)
			})
			return slices.DeleteFunc(items, func(h model.HomeworkTA) bool {
				return outside(h.Deadline) || status == "pending" && h.UnsubmittedCount == 0 || status == "submitted" && h.SubmittedCount == 0 || status == "graded" && h.GradedCount == 0
			}), err
		}
		items, err := collect(ctx, a, course, a.studentWork)
		return slices.DeleteFunc(items, func(h model.Homework) bool {
			return outside(h.Deadline) || status == "pending" && h.Submitted || status == "submitted" && !h.Submitted || status == "graded" && !h.Graded
		}), err
	})
	courseFlag(list, &course)
	list.Flags().StringVar(&status, "status", "all", "Filter by status (pending, submitted, graded, all)")
	list.Flags().DurationVar(&due, "due-within", 0, "Upcoming deadline window, e.g. 72h")
	lookup := func(ctx context.Context, id string) (model.Homework, error) {
		return find(ctx, a, course, "homework", a.studentWork, func(h model.Homework) bool { return h.ID == id || h.BaseID == id })
	}
	show := a.add(g, "show <id>", "Show instructions, submissions and feedback", func(ctx context.Context, args []string) (any, error) { return lookup(ctx, args[0]) })
	courseFlag(show, &course)
	download := a.add(g, "download <id>", "Download assignment attachments", func(ctx context.Context, args []string) (any, error) {
		parts := []string{"attachment", "answer", "submitted", "grade"}
		if part != "all" && !slices.Contains(parts, part) {
			return nil, invalid("unknown homework attachment part")
		}
		h, err := lookup(ctx, args[0])
		if err != nil {
			return nil, err
		}
		var files []model.DownloadResult
		for i, f := range []*model.RemoteFile{h.Attachment, h.AnswerAttachment, h.SubmittedAttachment, h.GradeAttachment} {
			if f == nil || part != "all" && part != parts[i] {
				continue
			}
			target := dir
			if part == "all" {
				target = filepath.Join(dir, parts[i])
			}
			result, err := a.api.DownloadFile(ctx, f.DownloadURL, target+string(os.PathSeparator), f.Name, false)
			if err != nil {
				return nil, err
			}
			files = append(files, *result)
		}
		if len(files) == 0 {
			return nil, missing("homework attachment")
		}
		return files, nil
	})
	courseFlag(download, &course)
	download.Flags().StringVar(&part, "part", "all", "Select attachment, answer, submitted, grade or all")
	download.Flags().StringVarP(&dir, "output", "o", ".", "Output directory")

	var s submission
	submit := a.add(g, "submit <id>", "Preview or explicitly confirm a submission", func(ctx context.Context, args []string) (any, error) { return a.submit(ctx, args[0], s) })
	f := submit.Flags()
	f.StringVar(&s.content, "content", "", "Submission text")
	f.StringVar(&s.textPath, "content-file", "", "Read submission text from a file")
	f.StringVar(&s.file, "file", "", "File to upload")
	f.BoolVar(&s.remove, "remove-attachment", false, "Remove previous attachment")
	f.BoolVar(&s.dry, "dry-run", false, "Preview without submitting")
	f.BoolVar(&s.yes, "yes", false, "Confirm and submit")
	submit.MarkFlagsMutuallyExclusive("content", "content-file")
}

type submission struct {
	content, textPath, file string
	remove, dry, yes        bool
}

func (a *app) submit(ctx context.Context, id string, s submission) (any, error) {
	if strings.TrimSpace(id) == "" {
		return nil, invalid("missing homework ID")
	}
	if !s.dry && !s.yes {
		e := model.NewAppError(model.ErrConfirmationRequired, "submission requires explicit confirmation")
		e.Hint = "Run with --dry-run first. After user confirmation, rerun with --yes."
		return nil, e
	}
	if s.textPath != "" {
		data, err := os.ReadFile(s.textPath)
		if err != nil {
			return nil, err
		}
		s.content = string(data)
	}
	text := []rune(s.content)
	preview := model.SubmitPreview{HomeworkID: id, ContentLength: len(text), ContentPreview: string(text[:min(len(text), 240)]), AttachmentPath: s.file, RemoveAttachment: s.remove, DryRun: s.dry}
	if s.file != "" {
		info, err := os.Stat(s.file)
		if err != nil {
			return nil, err
		}
		if !info.Mode().IsRegular() {
			return nil, invalid("--file requires a regular file")
		}
		preview.AttachmentName, preview.AttachmentBytes = info.Name(), info.Size()
	}
	if s.dry {
		return preview, nil
	}
	if a.lang != "" {
		if err := a.api.SetLanguage(ctx, model.Language(a.lang)); err != nil {
			return nil, err
		}
	}
	err := a.api.SubmitHomework(ctx, client.HomeworkSubmitRequest{HomeworkID: id, Content: s.content, AttachmentPath: s.file, RemoveAttachment: s.remove})
	if err == nil {
		_ = a.store.CacheClear(a.profile)
	}
	return preview, err
}
