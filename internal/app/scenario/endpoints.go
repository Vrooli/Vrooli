package scenarioapp

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/vrooli/vrooli/internal/lifecycle"
	"github.com/vrooli/vrooli/internal/orchestrator"
	scenariomodel "github.com/vrooli/vrooli/internal/scenario"
	"github.com/vrooli/vrooli/internal/scenarioruntime"
)

func (s Service) Port(req PortRequest) (PortResponse, error) {
	if lifecycle.InSandbox() {
		return s.hostPort(req)
	}
	var (
		detail orchestrator.Detail
		err    error
	)
	if strings.TrimSpace(req.Path) != "" {
		detail, err = s.Scenarios.DetailAtPath(req.ScenarioName, req.Path)
	} else {
		detail, err = s.Scenarios.Detail(req.ScenarioName)
	}
	if err != nil {
		return PortResponse{}, err
	}
	listPorts := RuntimePortOutputs(detail.Details.PortBindings)
	portsMap := CopyIntMap(detail.Details.Ports)

	if req.PortName == "" {
		if detail.Details.Status != scenarioruntime.StatusRunning || len(portsMap) == 0 {
			errMessage := noRunningRuntimePortsMessage(req.ScenarioName, detail.Details.Status, len(detail.Details.PortBindings))
			if req.JSON {
				return PortResponse{List: &PortListOutput{
					Success:   false,
					Scenario:  req.ScenarioName,
					Ports:     []ListPortOutput{},
					Error:     errMessage,
					ErrorCode: "scenario_not_running",
				}}, nil
			}
			return PortResponse{}, errors.New(errMessage)
		}
		list := &PortListOutput{
			Success:  true,
			Scenario: req.ScenarioName,
			Ports:    listPorts,
		}
		if req.JSON {
			list.Metadata = map[string]int{"count": len(listPorts)}
		}
		return PortResponse{List: list}, nil
	}

	if detail.Details.Status != scenarioruntime.StatusRunning {
		errMessage := noRunningRuntimePortsMessage(req.ScenarioName, detail.Details.Status, len(detail.Details.PortBindings))
		if req.JSON {
			return PortResponse{Single: &PortSingleOutput{
				Success:   false,
				Scenario:  req.ScenarioName,
				PortName:  req.PortName,
				Error:     errMessage,
				ErrorCode: "scenario_not_running",
			}}, nil
		}
		return PortResponse{}, errors.New(errMessage)
	}

	resolved, ok := scenariomodel.ResolveRuntimePort(detail.Scenario.Manifest, detail.Details.PortBindings, portsMap, req.PortName)
	if !ok {
		if req.JSON {
			return PortResponse{Single: &PortSingleOutput{
				Success:   false,
				Scenario:  req.ScenarioName,
				PortName:  req.PortName,
				Error:     fmt.Sprintf("No running port named %s for scenario", req.PortName),
				ErrorCode: "port_not_found",
			}}, nil
		}
		return PortResponse{}, fmt.Errorf("no running port named %s for scenario %q", req.PortName, req.ScenarioName)
	}

	return PortResponse{Single: &PortSingleOutput{
		Success:  true,
		Scenario: req.ScenarioName,
		PortName: resolved.Key,
		Step:     resolved.Step,
		Port:     resolved.Port,
	}}, nil
}

func noRunningRuntimePortsMessage(scenarioName string, status string, bindingCount int) string {
	trimmedStatus := strings.TrimSpace(status)
	if trimmedStatus == "" {
		trimmedStatus = "unknown"
	}
	if bindingCount > 0 && trimmedStatus != scenarioruntime.StatusRunning {
		return fmt.Sprintf("runtime registry for scenario %q is %s with %d port binding(s), but only running runtimes expose ports; check `vrooli runtime supervisor status` and restart the scenario if needed", scenarioName, trimmedStatus, bindingCount)
	}
	return fmt.Sprintf("no running runtime ports found for scenario %q", scenarioName)
}

func (s Service) hostPort(req PortRequest) (PortResponse, error) {
	resp, err := lifecycle.RunScenario(context.Background(), lifecycle.ScenarioRequest{
		Action:   "port",
		Name:     req.ScenarioName,
		PortName: req.PortName,
	})
	if err != nil {
		return PortResponse{}, err
	}
	if req.PortName == "" {
		return PortResponse{}, fmt.Errorf("sandbox host port proxy requires a port name")
	}
	port, parseErr := parsePort(resp.Stdout)
	if parseErr != nil {
		return PortResponse{}, parseErr
	}
	return PortResponse{Single: &PortSingleOutput{
		Success:  true,
		Scenario: req.ScenarioName,
		PortName: req.PortName,
		Port:     port,
	}}, nil
}

func parsePort(output string) (int, error) {
	match := regexp.MustCompile(`\b(\d{2,5})\b`).FindStringSubmatch(output)
	if len(match) < serviceParameterC {
		return 0, fmt.Errorf("host port proxy returned no port in %q", strings.TrimSpace(output))
	}
	port, err := strconv.Atoi(match[1])
	if err != nil {
		return 0, fmt.Errorf("parse host port proxy output: %w", err)
	}
	return port, nil
}

func (s Service) Open(req OpenRequest) (OpenOutput, error) {
	resolved, err := s.Scenarios.ResolvePort(req.ScenarioName, req.PortName)
	if err != nil {
		return OpenOutput{}, err
	}
	if !req.PrintURL && !req.JSON {
		if err := s.OpenURL(resolved.URL); err != nil {
			return OpenOutput{}, err
		}
		return OpenOutput{}, nil
	}
	return OpenOutput{
		Success:  true,
		Scenario: req.ScenarioName,
		PortName: resolved.Name,
		Port:     resolved.Port,
		URL:      resolved.URL,
	}, nil
}

func envPortMap(manifest scenariomodel.ServiceManifest, ports map[string]int) map[string]int {
	out := make(map[string]int, len(ports))
	for portName, port := range ports {
		envVar := manifest.PortEnvVar(portName)
		if envVar == "" {
			envVar = strings.ToUpper(strings.ReplaceAll(portName, "-", "_")) + "_PORT"
		}
		out[envVar] = port
	}
	return out
}

func endpointOutputs(manifest scenariomodel.ServiceManifest, ports map[string]int) []EndpointOutput {
	endpoints := scenariomodel.RuntimeEndpoints(manifest, ports)
	if len(endpoints) == 0 {
		return nil
	}
	out := make([]EndpointOutput, 0, len(endpoints))
	for _, endpoint := range endpoints {
		out = append(out, EndpointOutput{
			Name:        endpoint.Name,
			Key:         endpoint.Key,
			Description: endpoint.Description,
			Port:        endpoint.Port,
			URL:         endpoint.URL,
		})
	}
	return out
}
