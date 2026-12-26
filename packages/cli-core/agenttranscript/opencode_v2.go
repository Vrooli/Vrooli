package agenttranscript

import (
	"encoding/json"
	"strconv"
	"strings"
)

// OpenCodeV2Message is an identity and text projection of one V2 API message.
// It retains API timestamps and part indexes needed by the consumer's native
// message store.
type OpenCodeV2Message struct {
	ID        string
	Role      string
	Created   int64
	Completed int64
	Parts     []OpenCodeV2Part
}

// OpenCodeV2Part is one text part projected from a V2 message.
type OpenCodeV2Part struct {
	ID        string
	MessageID string
	Type      string
	Text      string
}

// OpenCodeV2MessagePage contains projected messages and the next API cursor.
type OpenCodeV2MessagePage struct {
	Messages []OpenCodeV2Message
	Next     string
}

// ParseOpenCodeV2MessagePage decodes one V2 API page while preserving message
// identity, timestamps and original content indexes. Archive-only projections
// intentionally omit some of this data, so the HTTP consumer uses this richer
// page contract instead of coercing it into ParseMessages.
func ParseOpenCodeV2MessagePage(data []byte) (OpenCodeV2MessagePage, error) {
	var page struct {
		Data []struct {
			ID   string `json:"id"`
			Type string `json:"type"`
			Text string `json:"text"`
			Time struct {
				Created   int64 `json:"created"`
				Completed int64 `json:"completed"`
			} `json:"time"`
			Content []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"content"`
		} `json:"data"`
		Cursor struct {
			Next string `json:"next"`
		} `json:"cursor"`
	}
	if err := json.Unmarshal(data, &page); err != nil {
		return OpenCodeV2MessagePage{}, err
	}
	result := OpenCodeV2MessagePage{Next: page.Cursor.Next}
	for _, item := range page.Data {
		message := OpenCodeV2Message{ID: item.ID, Created: item.Time.Created, Completed: item.Time.Completed}
		switch item.Type {
		case "user":
			message.Role = "user"
			message.Parts = []OpenCodeV2Part{{ID: item.ID + "_text", MessageID: item.ID, Type: "text", Text: item.Text}}
		case "assistant":
			message.Role = "assistant"
			for index, content := range item.Content {
				if content.Type == "text" && strings.TrimSpace(content.Text) != "" {
					message.Parts = append(message.Parts, OpenCodeV2Part{ID: item.ID + "_" + strconv.Itoa(index), MessageID: item.ID, Type: "text", Text: content.Text})
				}
			}
		default:
			continue
		}
		result.Messages = append(result.Messages, message)
	}
	return result, nil
}
