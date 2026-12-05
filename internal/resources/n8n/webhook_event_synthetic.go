package n8n

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

func validateExportedSyntheticWebhook(data []byte, expectedWorkflowID string) (syntheticWebhookRoute, error) {
	var exports []exportedSyntheticWorkflow
	decoder := json.NewDecoder(bytes.NewReader(data))
	if err := checkUniqueJSONValue(decoder); err != nil {
		return syntheticWebhookRoute{}, errors.New("workflow export has duplicate or malformed JSON fields")
	}
	if _, err := decoder.Token(); err != io.EOF {
		return syntheticWebhookRoute{}, errors.New("workflow export contains trailing JSON")
	}
	if err := json.Unmarshal(data, &exports); err != nil || len(exports) != 1 {
		return syntheticWebhookRoute{}, errors.New("workflow export must contain exactly one workflow")
	}
	workflow := exports[0]
	if workflow.ID != expectedWorkflowID || workflow.Active == nil || *workflow.Active || len(workflow.Nodes) == 0 || len(workflow.Nodes) > 256 {
		return syntheticWebhookRoute{}, errors.New("workflow export identity or node count is invalid")
	}
	webhookCount := 0
	responseNodeCount := 0
	responseNodeMode := false
	var route syntheticWebhookRoute
	for _, node := range workflow.Nodes {
		if _, allowed := syntheticWebhookNodeAllowlist[node.Type]; !allowed {
			return syntheticWebhookRoute{}, errors.New("workflow node type is outside the synthetic webhook execution profile")
		}
		if node.Disabled {
			continue
		}
		if node.Type == "n8n-nodes-base.httpRequest" {
			if err := validateSyntheticHTTPNode(node.Parameters); err != nil {
				return syntheticWebhookRoute{}, err
			}
		}
		if node.Type == "n8n-nodes-base.googleSheets" || node.Type == "n8n-nodes-base.gmail" {
			if err := validateSyntheticWebhookIntegrationNode(node.Type, node.Parameters); err != nil {
				return syntheticWebhookRoute{}, err
			}
		}
		if node.Type == "n8n-nodes-base.respondToWebhook" {
			responseNodeCount++
		}
		if node.Type != "n8n-nodes-base.webhook" {
			continue
		}
		webhookCount++
		method, _ := node.Parameters["httpMethod"].(string)
		path, _ := node.Parameters["path"].(string)
		multiple, _ := node.Parameters["multipleMethods"].(bool)
		auth, _ := node.Parameters["authentication"].(string)
		responseMode, _ := node.Parameters["responseMode"].(string)
		responseNodeMode = responseMode == "responseNode"
		if multiple || !syntheticWebhookMethodAllowed(method) || !syntheticWebhookPathPattern.MatchString(path) || auth != "" && auth != "none" || responseMode != "lastNode" && !responseNodeMode {
			return syntheticWebhookRoute{}, errors.New("workflow Webhook must use one static unauthenticated supported-method route with a supported response mode")
		}
		route = syntheticWebhookRoute{Method: method, Path: "/webhook/" + path}
	}
	if webhookCount != 1 {
		return syntheticWebhookRoute{}, errors.New("workflow must contain exactly one enabled Webhook trigger")
	}
	if responseNodeMode && responseNodeCount == 0 {
		return syntheticWebhookRoute{}, errors.New("responseNode mode requires at least one enabled Respond to Webhook node")
	}
	return route, nil
}

// Native service nodes in the webhook owner profile are admitted by static
// operation only. Their real vendor APIs are replaced with exact task routes;
// wildcard credentials, selectors and arbitrary API operations are rejected.
func validateSyntheticWebhookIntegrationNode(nodeType string, parameters map[string]any) error {
	resource, _ := parameters["resource"].(string)
	operation, _ := parameters["operation"].(string)
	switch nodeType {
	case "n8n-nodes-base.googleSheets":
		if resource != "sheet" || operation != "append" {
			return errors.New("synthetic webhook Google Sheets supports only Sheet Append")
		}
		documentID := syntheticSelector(parameters["documentId"])
		sheetName := syntheticSelector(parameters["sheetName"])
		if !syntheticWebhookSelectorPattern.MatchString(documentID) || !syntheticWebhookSelectorPattern.MatchString(sheetName) {
			return errors.New("synthetic webhook Google Sheets requires bounded static document and sheet selectors")
		}
	case "n8n-nodes-base.gmail":
		if resource != "message" || operation != "send" {
			return errors.New("synthetic webhook Gmail supports only Message Send")
		}
		recipient, _ := parameters["sendTo"].(string)
		subject, _ := parameters["subject"].(string)
		message, _ := parameters["message"].(string)
		emailType, _ := parameters["emailType"].(string)
		if !syntheticWebhookEmailPattern.MatchString(recipient) || len(recipient) > 254 || len(subject) == 0 || len(subject) > 256 || strings.HasPrefix(subject, "=") || len(message) == 0 || len(message) > 8192 || strings.HasPrefix(message, "=") || emailType != "text" && emailType != "html" {
			return errors.New("synthetic webhook Gmail requires bounded static synthetic recipient and message fields")
		}
	default:
		return errors.New("native service node is outside the synthetic webhook profile")
	}
	return nil
}

func syntheticSelector(value any) string {
	if direct, ok := value.(string); ok {
		return direct
	}
	if locator, ok := value.(map[string]any); ok {
		selected, _ := locator["value"].(string)
		return selected
	}
	return ""
}

func syntheticWebhookMethodAllowed(method string) bool {
	switch method {
	case http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete, http.MethodHead:
		return true
	default:
		return false
	}
}

func validateSyntheticHTTPNode(parameters map[string]any) error {
	raw, _ := parameters["url"].(string)
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme != "http" || parsed.Port() != strconv.Itoa(syntheticHTTPMockPort) || parsed.User != nil || parsed.Fragment != "" || !httpMockHostPattern.MatchString(strings.ToLower(parsed.Hostname())) {
		return errors.New("workflow HTTP Request must target an exact synthetic.invalid host on the fixed HTTP mock port")
	}
	if containsSyntheticHTTPProxyOption(parameters) {
		return errors.New("workflow HTTP Request proxy settings are not allowed")
	}
	return nil
}

func containsSyntheticHTTPProxyOption(value any) bool {
	switch typed := value.(type) {
	case map[string]any:
		for key, child := range typed {
			normalized := strings.ToLower(strings.NewReplacer("_", "", "-", "").Replace(key))
			if normalized == "proxy" || normalized == "httpproxy" || normalized == "proxyurl" {
				return true
			}
			if containsSyntheticHTTPProxyOption(child) {
				return true
			}
		}
	case []any:
		for _, child := range typed {
			if containsSyntheticHTTPProxyOption(child) {
				return true
			}
		}
	}
	return false
}
