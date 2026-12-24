package cli

import (
	"context"

	"github.com/spf13/cobra"
	"github.com/wkj2333666/xuetang-cli/internal/client"
	"github.com/wkj2333666/xuetang-cli/internal/model"
)

func (a *app) courses() {
	user := group(a.root, "user", "Account information")
	a.add(user, "info", "Show the active user", func(ctx context.Context, _ []string) (any, error) { return a.api.GetUserInfo(ctx, a.courseRole()) })
	sem := group(a.root, "semesters", "Academic terms")
	a.add(sem, "current", "Show the current term", func(ctx context.Context, _ []string) (any, error) { return a.api.GetCurrentSemester(ctx) })
	a.add(sem, "list", "List semester IDs", func(ctx context.Context, _ []string) (any, error) {
		return a.api.GetSemesterIDList(ctx, a.courseRole())
	})
	courses := group(a.root, "courses", "Manage courses")
	a.add(courses, "list", "List courses for the semester", func(ctx context.Context, _ []string) (any, error) { return a.selected(ctx, "") })
	sort := a.add(courses, "sort <id> [<id> ...]", "Set course display order", func(ctx context.Context, args []string) (any, error) { return a.changed(a.api.SortCourses(ctx, args)) })
	sort.Args = cobra.MinimumNArgs(1)
	a.add(courses, "students <course>", "Show the course roster", func(ctx context.Context, args []string) (any, error) {
		course, err := a.resolve(ctx, args[0])
		if err != nil {
			return nil, err
		}
		return a.api.GetStudentList(ctx, course.ID)
	})
}

func courseFlag(c *cobra.Command, q *string) {
	c.Flags().StringVar(q, "course", "", "Course ID, number or name")
}

func (a *app) selected(ctx context.Context, q string) ([]model.CourseInfo, error) {
	if a.semester == "" {
		sem, err := a.api.GetCurrentSemester(ctx)
		if err != nil {
			return nil, err
		}
		a.semester = sem.ID
	}
	courses, err := a.api.GetCourseList(ctx, a.semester, a.courseRole())
	if err != nil || q == "" {
		return courses, err
	}
	course, err := client.ResolveCourse(courses, q)
	if err != nil {
		return nil, err
	}
	return []model.CourseInfo{course}, nil
}

func (a *app) resolve(ctx context.Context, q string) (model.CourseInfo, error) {
	if q == "" {
		return model.CourseInfo{}, invalid("a course is required")
	}
	courses, err := a.selected(ctx, q)
	if err != nil {
		return model.CourseInfo{}, err
	}
	return courses[0], nil
}

type fetchList[T any] func(context.Context, string, model.CourseType) ([]T, error)

func collect[T any](ctx context.Context, a *app, q string, fetch fetchList[T]) ([]T, error) {
	courses, err := a.selected(ctx, q)
	if err != nil {
		return nil, err
	}
	result := []T{}
	for _, course := range courses {
		items, err := fetch(ctx, course.ID, a.courseRole())
		if err != nil {
			return nil, err
		}
		result = append(result, items...)
	}
	return result, nil
}

func find[T any](ctx context.Context, a *app, q, what string, fetch fetchList[T], match func(T) bool) (T, error) {
	var zero T
	courses, err := a.selected(ctx, q)
	if err != nil {
		return zero, err
	}
	for _, course := range courses {
		items, err := fetch(ctx, course.ID, a.courseRole())
		if err != nil {
			return zero, err
		}
		for _, item := range items {
			if match(item) {
				return item, nil
			}
		}
	}
	return zero, missing(what)
}
