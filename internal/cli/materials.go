package cli

import (
	"context"
	"os"
	"slices"
	"strings"

	"github.com/wkj2333666/xuetang-cli/internal/model"
)

func (a *app) materials() {
	g := group(a.root, "files", "List and download course materials")
	var course, category, query, path, dir string
	var newOnly bool
	list := a.add(g, "list", "Find course materials", func(ctx context.Context, _ []string) (any, error) {
		files, err := collect(ctx, a, course, a.api.GetFileList)
		return slices.DeleteFunc(files, func(f model.CourseFile) bool {
			if category != "" && (f.Category == nil || f.Category.ID != category && !strings.Contains(strings.ToLower(f.Category.Title), strings.ToLower(category))) {
				return true
			}
			return newOnly && !f.IsNew || !strings.Contains(strings.ToLower(f.Title+" "+f.Description), strings.ToLower(query))
		}), err
	})
	courseFlag(list, &course)
	list.Flags().StringVar(&category, "category", "", "Category ID or title")
	list.Flags().BoolVar(&newOnly, "new-only", false, "Only include new files")
	list.Flags().StringVar(&query, "query", "", "Match title or description")
	a.add(g, "categories <course>", "List course file categories", func(ctx context.Context, args []string) (any, error) {
		c, err := a.resolve(ctx, args[0])
		if err != nil {
			return nil, err
		}
		return a.api.GetFileCategoryList(ctx, c.ID, a.courseRole())
	})
	download := a.add(g, "download <file-id>", "Download a course file", func(ctx context.Context, args []string) (any, error) {
		file, err := find(ctx, a, course, "file", a.api.GetFileList, func(f model.CourseFile) bool { return f.ID == args[0] || f.FileID == args[0] })
		if err != nil {
			return nil, err
		}
		return a.api.DownloadFile(ctx, file.DownloadURL, path, file.Title, false)
	})
	courseFlag(download, &course)
	download.Flags().StringVarP(&path, "output", "o", ".", "Destination path")
	syncFiles := a.add(g, "sync", "Download missing or changed course files", func(ctx context.Context, _ []string) (any, error) {
		if dir == "" {
			return nil, invalid("provide an output directory with -o")
		}
		c, err := a.resolve(ctx, course)
		if err != nil {
			return nil, err
		}
		return a.api.SyncCourseFiles(ctx, c, dir, category, a.courseRole())
	})
	courseFlag(syncFiles, &course)
	syncFiles.Flags().StringVarP(&dir, "output", "o", "", "Output directory")
	syncFiles.Flags().StringVar(&category, "category", "", "Category ID or title")
	_ = syncFiles.MarkFlagRequired("output")
	_ = syncFiles.MarkFlagRequired("course")
	a.notices()
}

func (a *app) notices() {
	g := group(a.root, "notices", "Course announcements", "notifications")
	var course, dir string
	var unread, important, expired bool
	fetch := func(ctx context.Context, id string, role model.CourseType) ([]model.Notification, error) {
		return a.api.GetNotificationList(ctx, id, role, expired)
	}
	list := a.add(g, "list", "List announcements", func(ctx context.Context, _ []string) (any, error) {
		items, err := collect(ctx, a, course, fetch)
		return slices.DeleteFunc(items, func(n model.Notification) bool { return unread && n.HasRead || important && !n.MarkedImportant }), err
	})
	courseFlag(list, &course)
	list.Flags().BoolVar(&unread, "unread-only", false, "Only unread notices")
	list.Flags().BoolVar(&important, "important-only", false, "Only important notices")
	list.Flags().BoolVar(&expired, "include-expired", false, "Include expired notices")
	lookup := func(ctx context.Context, id string) (model.Notification, error) {
		expired = true
		return find(ctx, a, course, "notice", fetch, func(n model.Notification) bool { return n.ID == id })
	}
	show := a.add(g, "show <notice-id>", "Read an announcement", func(ctx context.Context, args []string) (any, error) { return lookup(ctx, args[0]) })
	courseFlag(show, &course)
	download := a.add(g, "download <notice-id>", "Save a notice attachment", func(ctx context.Context, args []string) (any, error) {
		n, err := lookup(ctx, args[0])
		if err != nil {
			return nil, err
		}
		if n.Attachment == nil {
			return nil, missing("notice attachment")
		}
		return a.api.DownloadFile(ctx, n.Attachment.DownloadURL, dir+string(os.PathSeparator), n.Attachment.Name, false)
	})
	courseFlag(download, &course)
	download.Flags().StringVarP(&dir, "output", "o", ".", "Output directory")
}
