package resourcefixture

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	testkitgo "github.com/vrooli/repo-contract-go/repocontracttest"
)

func WriteFakeDocker(t *testing.T) string {
	t.Helper()

	dir := t.TempDir()
	stateFile := filepath.Join(dir, "docker-state.txt")
	scriptPath := filepath.Join(dir, "docker")
	script := `#!/usr/bin/env bash
set -e
state_file="${FAKE_DOCKER_STATE}"
cmd="${1:-}"
shift || true

case "$cmd" in
  compose)
    while [[ $# -gt 0 ]]; do
      case "$1" in
        -f|--project-name)
          shift 2
          ;;
        *)
          break
          ;;
      esac
    done
    subcmd="${1:-}"
    shift || true
    case "$subcmd" in
      ps)
        if [[ "${1:-}" == "-a" ]]; then
          shift
        fi
        if [[ "${1:-}" == "--format" ]]; then
          shift 2
        fi
        if [[ -f "$state_file" ]]; then
          state="$(tr -d '\n' < "$state_file")"
          if [[ "$state" == "running" ]]; then
            printf '[{"Service":"app","State":"running","Health":"healthy"}]'
          else
            printf '[{"Service":"app","State":"exited","Health":""}]'
          fi
        else
          printf '[]'
        fi
        exit 0
        ;;
      pull|up)
        printf 'running\n' > "$state_file"
        exit 0
        ;;
      stop)
        printf 'stopped\n' > "$state_file"
        exit 0
        ;;
      down)
        rm -f "$state_file"
        exit 0
        ;;
      logs)
        echo "fixture logs"
        exit 0
        ;;
    esac
    ;;
  image)
    if [[ "${1:-}" == "inspect" ]]; then
      exit 0
    fi
    ;;
  container)
    if [[ "${1:-}" == "inspect" ]]; then
      shift || true
      if [[ -f "$state_file" ]]; then
        state="$(tr -d '\n' < "$state_file")"
        if [[ "$state" == "running" ]]; then
          printf '{"Running":true}'
        else
          printf '{"Running":false}'
        fi
        exit 0
      fi
      echo "Error: No such container" >&2
      exit 1
    fi
    ;;
  network)
    if [[ "${1:-}" == "inspect" && -f "$state_file" ]]; then
      exit 0
    fi
    echo "Error: No such network" >&2
    exit 1
    ;;
  inspect)
    if [[ -f "$state_file" ]]; then
      state="$(tr -d '\n' < "$state_file")"
      if [[ "$state" == "running" ]]; then
        printf '{"Running":true}'
      else
        printf '{"Running":false}'
      fi
      exit 0
    fi
    echo "Error: No such object" >&2
    exit 1
    ;;
  run)
    printf 'running\n' > "$state_file"
    echo "container-id"
    exit 0
    ;;
  start)
    printf 'running\n' > "$state_file"
    exit 0
    ;;
  stop)
    printf 'stopped\n' > "$state_file"
    exit 0
    ;;
  restart)
    printf 'running\n' > "$state_file"
    exit 0
    ;;
  rm)
    rm -f "$state_file"
    exit 0
    ;;
  logs)
    echo "fixture logs"
    exit 0
    ;;
esac

echo "unexpected docker invocation: $cmd $*" >&2
exit 1
`
	testkitgo.WriteExecutable(t, scriptPath, script)
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("FAKE_DOCKER_STATE", stateFile)
	return stateFile
}

func UseSystemLookPath(t *testing.T, target *func(file string) (string, error)) {
	t.Helper()
	original := *target
	*target = exec.LookPath
	t.Cleanup(func() {
		*target = original
	})
}

func cloneIntMap(values map[string]int) map[string]int {
	if len(values) == 0 {
		return map[string]int{}
	}
	cloned := make(map[string]int, len(values))
	for key, value := range values {
		cloned[key] = value
	}
	return cloned
}

func cloneTemplateVarMap(vars map[string]ResourceTemplateVar) map[string]ResourceTemplateVar {
	if len(vars) == 0 {
		return nil
	}
	cloned := make(map[string]ResourceTemplateVar, len(vars))
	for name, spec := range vars {
		cloned[name] = spec
	}
	return cloned
}

func cloneTemplateDocs(docs map[string]string) map[string]string {
	if len(docs) == 0 {
		return nil
	}
	cloned := make(map[string]string, len(docs))
	for name, path := range docs {
		cloned[name] = path
	}
	return cloned
}

func cloneStringMap(values map[string]string) map[string]string {
	if len(values) == 0 {
		return map[string]string{}
	}
	cloned := make(map[string]string, len(values))
	for key, value := range values {
		cloned[key] = value
	}
	return cloned
}
