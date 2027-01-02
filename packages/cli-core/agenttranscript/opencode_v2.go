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
	CreditProvider  string
	ID              string
	Role            string
	Created         int64
	Completed       int64
	Parts           []OpenCodeV2Part
	ModelID         string
	Tokens          OpenCodeTokens
	Finish          string
	SuccessfulTools int
}

type OpenCodeTokens struct {
	Input, Output, Reasoning int64
	Cache                    struct{ Read, Write int64 }
}

// OpenCodeToolSucceeded checks the completed process result before
// attributing activity to a goal. Keep tool input and output out of prose.
func OpenCodeToolSucceeded(name string, raw json.RawMessage) bool {
	var state struct {
		Status   string
		Metadata struct {
			Exit     *int
			Metadata *struct{ Exit *int }
		}
	}
	if name == "" || json.Unmarshal(raw, &state) != nil || state.Status != "completed" {
		return false
	}
	if name != "bash" && name != "shell" {
		return true
	}
	exit := state.Metadata.Exit
	if inner := state.Metadata.Metadata; inner != nil {
		exit = inner.Exit
	}
	return exit != nil && *exit == 0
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
			Error json.RawMessage
			ID    string `json:"id"`
			Type  string `json:"type"`
			Text  string `json:"text"`
			Time  struct {
				Created   int64 `json:"created"`
				Completed int64 `json:"completed"`
			} `json:"time"`
			Model   struct{ ID, ProviderID string }
			Finish  string
			Tokens  OpenCodeTokens
			Content []struct {
				Name  string
				State json.RawMessage
				Type  string `json:"type"`
				Text  string `json:"text"`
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
			message.Finish = item.Finish
			// Only a typed terminal provider refusal is credit evidence. Do not
			// retain the provider response body or infer billing from user text.
			var failure struct {
				Type   string
				Status int
			}
			if item.Finish == "error" && item.Time.Completed > 0 && json.Unmarshal(item.Error, &failure) == nil && failure.Type == "provider.quota" && failure.Status == 402 {
				message.CreditProvider = item.Model.ProviderID
			}
			message.ModelID, message.Tokens = item.Model.ID, item.Tokens
			if item.Model.ProviderID != "" && message.ModelID != "" {
				message.ModelID = item.Model.ProviderID + "/" + message.ModelID
			}
			for index, content := range item.Content {
				if content.Type == "tool" && OpenCodeToolSucceeded(content.Name, content.State) {
					message.SuccessfulTools++
				}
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
