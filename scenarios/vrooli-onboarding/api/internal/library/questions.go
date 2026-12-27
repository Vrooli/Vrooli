package library

import (
	"log/slog"
	"net/url"

	libraryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library"
)

// Question is something that Vrooli asks a person before it can go on, such as how
// to open the saved keys. Both texts are the owner's own.
type Question struct{ Title, Detail string }

// Asking is one computer with open questions.
type Asking struct {
	Target, Name string
	Questions    []Question
}

// QuestionsID names the item about the open questions of the computer that says it.
const QuestionsID = "questions"

// thisPage is the page of the computer whose Home it is, also when that Home is
// shown on another computer. Questions are answered on the page of their computer.
const thisPage = "/computer"

func pageOf(target string) string { return "/computers/" + url.PathEscape(target) }

// askPerson puts the open questions on Home, one item for each computer. Those of
// this computer come first, because what waits for them can be anything.
func (l *Library) askPerson(now *look) {
	if l.Questions != nil {
		open, err := l.Questions()
		if err != nil {
			slog.Default().Warn("the open questions of this computer are not known", "error", err)
		}
		if item := questionItem(QuestionsID, "Vrooli", thisPage, open); item != nil {
			now.attention = append([]*libraryv1.Attention{item}, now.attention...)
		}
	}
	if l.Elsewhere != nil {
		for _, other := range l.Elsewhere() {
			if item := questionItem(QuestionsID+":"+other.Target, other.Name, pageOf(other.Target), other.Questions); item != nil {
				now.attention = append(now.attention, item)
			}
		}
	}
}

func questionItem(id, who, page string, open []Question) *libraryv1.Attention {
	if len(open) == 0 {
		return nil
	}
	item := &libraryv1.Attention{Id: id, Title: who + " has a question for you", Detail: sentence(open[0].Title)}
	label := "Answer it"
	if len(open) > 1 {
		titles := make([]string, 0, len(open))
		for _, question := range open {
			titles = append(titles, question.Title)
		}
		item.Title, item.Detail, label = who+" has "+count(len(open), "question")+" for you", sentence(list(titles)), "Answer them"
	} else if open[0].Detail != "" {
		item.Detail += " " + sentence(open[0].Detail)
	}
	item.Actions = []*libraryv1.AttentionAction{{Label: label, Recommended: true, Act: &libraryv1.AttentionAction_Href{Href: page}}}
	return item
}
