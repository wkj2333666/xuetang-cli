package cli

import (
	"context"
	"slices"
	"time"

	"github.com/spf13/cobra"
	"github.com/wkj2333666/xuetang-cli/internal/model"
)

func (a *app) community() {
	var course string
	d := group(a.root, "discussions", "Course forums")
	a.add(d, "boards <course>", "List discussion boards", func(ctx context.Context, args []string) (any, error) {
		c, err := a.resolve(ctx, args[0])
		if err != nil {
			return nil, err
		}
		return a.api.GetDiscussionBoardList(ctx, c.ID, a.courseRole())
	})
	threads := a.add(d, "list", "List discussion threads", func(ctx context.Context, _ []string) (any, error) {
		return collect(ctx, a, course, a.api.GetDiscussionList)
	})
	courseFlag(threads, &course)
	questions := group(a.root, "questions", "Course Q&A")
	answers := a.add(questions, "list", "List answered questions", func(ctx context.Context, _ []string) (any, error) {
		return collect(ctx, a, course, a.api.GetAnsweredQuestionList)
	})
	courseFlag(answers, &course)
	surveys := group(a.root, "questionnaires", "Surveys, forms and votes", "qnr")
	var active bool
	fetch := func(ctx context.Context, id string, _ model.CourseType) ([]model.Questionnaire, error) {
		return a.api.GetQuestionnaireList(ctx, id, active)
	}
	list := a.add(surveys, "list", "List questionnaires", func(ctx context.Context, _ []string) (any, error) {
		items, err := collect(ctx, a, course, fetch)
		now := time.Now()
		if active {
			items = slices.DeleteFunc(items, func(q model.Questionnaire) bool { return !ongoing(q, now) })
		}
		return items, err
	})
	courseFlag(list, &course)
	list.Flags().BoolVar(&active, "ongoing-only", false, "Only open, unsubmitted questionnaires")
	show := a.add(surveys, "show <id>", "Show questions and options", func(ctx context.Context, args []string) (any, error) {
		return find(ctx, a, course, "questionnaire", fetch, func(q model.Questionnaire) bool { return q.ID == args[0] })
	})
	courseFlag(show, &course)
	_ = show.MarkFlagRequired("course")
}

func (a *app) personal() {
	favorites := group(a.root, "favorites", "Manage favorites")
	comments := group(a.root, "comments", "Manage personal notes")
	var course, kind string
	for _, g := range []*cobra.Command{favorites, comments} {
		list := a.add(g, "list", "List "+g.Name(), func(ctx context.Context, _ []string) (any, error) {
			id := ""
			if course != "" {
				c, err := a.resolve(ctx, course)
				if err != nil {
					return nil, err
				}
				id = c.ID
			}
			if g == favorites {
				return a.api.GetFavorites(ctx, id, model.ContentType(kind))
			}
			return a.api.GetComments(ctx, id, model.ContentType(kind))
		})
		courseFlag(list, &course)
		list.Flags().StringVar(&kind, "type", "", "Content type (notification, file, homework, discussion, question, questionnaire)")
	}
	a.add(favorites, "add <type> <id>", "Save a favorite", func(ctx context.Context, args []string) (any, error) {
		return a.changed(a.api.AddFavorite(ctx, model.ContentType(args[0]), args[1]))
	})
	a.add(favorites, "remove <id>", "Remove a favorite", func(ctx context.Context, args []string) (any, error) {
		return a.changed(a.api.RemoveFavorite(ctx, args[0]))
	})
	a.add(favorites, "pin <id>", "Pin a favorite", func(ctx context.Context, args []string) (any, error) {
		return a.changed(a.api.PinFavorite(ctx, args[0]))
	})
	a.add(favorites, "unpin <id>", "Unpin a favorite", func(ctx context.Context, args []string) (any, error) {
		return a.changed(a.api.UnpinFavorite(ctx, args[0]))
	})
	a.add(comments, "set <type> <id> <text>", "Write a note", func(ctx context.Context, args []string) (any, error) {
		return a.changed(a.api.SetComment(ctx, model.ContentType(args[0]), args[1], args[2]))
	})
	a.add(comments, "clear <type> <id>", "Clear a note", func(ctx context.Context, args []string) (any, error) {
		return a.changed(a.api.SetComment(ctx, model.ContentType(args[0]), args[1], ""))
	})

	calendar := group(a.root, "calendar", "Registrar timetable")
	var from, to string
	var grad bool
	list := a.add(calendar, "list", "Show scheduled classes", func(ctx context.Context, _ []string) (any, error) {
		const layout = "20060102"
		start := time.Now().In(time.FixedZone("UTC+8", 8*3600))
		if from == "" {
			from = start.Format(layout)
		} else {
			var err error
			start, err = time.Parse(layout, from)
			if err != nil {
				return nil, invalid("expected --from YYYYMMDD")
			}
		}
		if to == "" {
			to = start.AddDate(0, 0, 6).Format(layout)
		}
		return a.api.GetCalendar(ctx, from, to, grad)
	})
	list.Flags().StringVar(&from, "from", "", "First day (YYYYMMDD, default today)")
	list.Flags().StringVar(&to, "to", "", "Last day (YYYYMMDD, default six days after start)")
	list.Flags().BoolVar(&grad, "graduate", false, "Use the graduate timetable")
}
