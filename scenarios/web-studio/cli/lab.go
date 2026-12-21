package main

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"strings"
)

func cmdLab(args []string) error {
	if len(args) > 0 && args[0] == "dispatch" {
		return cmdLabDispatch(args[1:])
	}
	method, path, body, err := labRequest(args)
	if err != nil {
		return err
	}
	var result any
	if err = doReq(method, "/api/v1/lab"+path, body, &result); err != nil {
		return err
	}
	printJSON(result)
	return nil
}

func labRequest(args []string) (string, string, any, error) {
	invalid := fmt.Errorf("usage: web-studio lab list | batch FILE | review FILE | schedule FILE | claim AGENT | complete ID FILE")
	if len(args) == 1 && args[0] == "list" {
		return "GET", "", nil, nil
	}
	if len(args) < 2 {
		return "", "", nil, invalid
	}
	op := args[0]
	if op == "claim" && len(args) == 2 && strings.TrimSpace(args[1]) != "" {
		return "POST", "/claim", map[string]string{"agent": args[1]}, nil
	}
	method := "POST"
	path := map[string]string{"batch": "/jobs", "review": "/reviews", "schedule": "/schedule"}[op]
	if op == "schedule" {
		method = "PUT"
	}
	if op == "complete" && len(args) == 3 && args[1] != "" && !strings.ContainsAny(args[1], "/.") {
		path = "/jobs/" + url.PathEscape(args[1]) + "/complete"
	} else if path == "" || len(args) != 2 {
		return "", "", nil, invalid
	}
	data, err := os.ReadFile(args[len(args)-1])
	if err != nil {
		return "", "", nil, err
	}
	var payload map[string]any
	if err = json.Unmarshal(data, &payload); err != nil || payload == nil {
		return "", "", nil, fmt.Errorf("expected a Lab JSON object in %s", args[len(args)-1])
	}
	if op == "complete" {
		if file, ok := payload["htmlFile"].(string); ok {
			html, err := os.ReadFile(file)
			if err != nil {
				return "", "", nil, err
			}
			payload["html"] = string(html)
			delete(payload, "htmlFile")
		}
	}
	return method, path, payload, nil
}
