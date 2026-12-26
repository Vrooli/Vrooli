package bahmnilite

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func (o *Owner) createEnv(id string) (string, error) {
	root, env, err := o.paths(id)
	if err != nil {
		return "", err
	}
	if err = os.MkdirAll(root, 0700); err != nil {
		return "", err
	}
	if st, e := os.Lstat(env); e == nil {
		if st.Mode()&os.ModeSymlink != 0 || st.Mode().Perm()&0o077 != 0 {
			return "", errors.New("refusing unsafe instance env file")
		}
		return env, nil
	}
	// Prevent a re-created secret file from silently attaching to old named volumes.
	if out, e := o.runner().Run(context.Background(), "volume", "ls", "-q", "--filter", "label="+"com.docker.compose.project="+project(id)); e == nil && strings.TrimSpace(string(out)) != "" {
		return "", errors.New("Bahmni Lite volumes exist without their private environment file; refusing to guess credentials")
	}
	b, err := os.ReadFile(filepath.Join(o.ResourceRoot, "upstream", "env.template"))
	if err != nil {
		return "", err
	}
	values := map[string]string{"INSTANCE_ID": id, "COMPOSE_PROFILES": "bahmni-lite", "CRATER_ADMIN_EMAIL": "admin@bahmni.local", "CRATER_ADMIN_NAME": "Synthetic Admin", "CRATER_COMPANY_NAME": "Synthetic Clinic", "CRATER_COMPANY_SLUG": "synthetic-clinic"}
	for _, im := range o.Images.Images {
		for key, binding := range imageEnvNames {
			value, ok, valueErr := binding.value(im)
			if valueErr != nil {
				return "", fmt.Errorf("build %s from pinned image %q: %w", key, im.Reference, valueErr)
			}
			if ok {
				values[key] = value
			}
		}
	}
	values["MYSQL_IMAGE_PIN"] = findImage(o.Images, "craterdb")
	secretKeys := map[string]bool{}
	for _, line := range strings.Split(string(b), "\n") {
		kv := strings.SplitN(line, "=", 2)
		if len(kv) == 2 && !strings.HasPrefix(strings.TrimSpace(kv[0]), "#") {
			k := strings.TrimSpace(kv[0])
			if strings.Contains(strings.ToUpper(k), "PASSWORD") || strings.Contains(strings.ToUpper(k), "TOKEN") {
				secretKeys[k] = true
			}
		}
	}
	for k := range secretKeys {
		if v, ok := values[k]; !ok || v == "" {
			values[k] = newSecret()
		}
	}
	var lines []string
	seen := map[string]bool{}
	for _, line := range strings.Split(string(b), "\n") {
		trim := strings.TrimSpace(line)
		if trim == "" || strings.HasPrefix(trim, "#") {
			lines = append(lines, line)
			continue
		}
		kv := strings.SplitN(line, "=", 2)
		if len(kv) != 2 {
			lines = append(lines, line)
			continue
		}
		k := strings.TrimSpace(kv[0])
		v, ok := values[k]
		if ok {
			lines = append(lines, k+"="+quoteEnv(v))
			seen[k] = true
		} else {
			lines = append(lines, line)
		}
	}
	for k, v := range values {
		if !seen[k] {
			lines = append(lines, k+"="+quoteEnv(v))
		}
	}
	content := strings.Join(lines, "\n")
	if err = os.WriteFile(env, []byte(content), 0600); err != nil {
		return "", err
	}
	if err = os.Chmod(env, 0600); err != nil {
		return "", err
	}
	return env, nil
}

type imageEnvBinding struct {
	service            string
	repository         string
	digestInComposeRef bool
}

func (b imageEnvBinding) value(image Image) (string, bool, error) {
	if image.Service != b.service {
		return "", false, nil
	}
	tagged, digest, hasDigest := strings.Cut(image.Reference, "@")
	repository, tag, hasTag := strings.Cut(tagged, ":")
	if repository != b.repository || !hasDigest || !hasTag || !strings.HasPrefix(digest, "sha256:") {
		return "", false, fmt.Errorf("expected repository:tag@sha256:digest")
	}
	if b.digestInComposeRef {
		return tag, true, nil
	}
	return tag + "@" + digest, true, nil
}

var imageEnvNames = map[string]imageEnvBinding{
	// Compose appends each digest from the source lock, so these variables retain
	// the selected version tags while the full image reference remains immutable.
	"PROXY_IMAGE_TAG":                 {service: "proxy", repository: "bahmni/proxy", digestInComposeRef: true},
	"OPENMRS_DB_IMAGE_NAME":           {service: "openmrsdb", repository: "bahmni/openmrs-db", digestInComposeRef: true},
	"METABASE_POSTGRES_IMAGE_TAG":     {service: "metabasedb", repository: "postgres", digestInComposeRef: true},
	"METABASE_IMAGE_TAG":              {service: "metabase", repository: "bahmni/bahmni-metabase", digestInComposeRef: true},
	"BAHMNI_MART_DB_IMAGE_TAG":        {service: "martdb", repository: "postgres", digestInComposeRef: true},
	"BAHMNI_MART_IMAGE_TAG":           {service: "mart", repository: "bahmni/bahmni-mart", digestInComposeRef: true},
	"SMS_SERVICE_IMAGE_TAG":           {service: "sms-service", repository: "bahmni/sms-service", digestInComposeRef: true},
	"CONFIG_IMAGE_TAG":                {service: "bahmni-config", repository: "bahmni/clinic-config", digestInComposeRef: true},
	"BAHMNI_LAB_IMAGE_TAG":            {service: "bahmni-lab", repository: "bahmni/bahmni-lab", digestInComposeRef: true},
	"OPENMRS_IMAGE_TAG":               {service: "openmrs", repository: "bahmni/openmrs", digestInComposeRef: true},
	"CRATER_PHP_IMAGE_TAG":            {service: "crater-php", repository: "bahmni/crater-php", digestInComposeRef: true},
	"CRATER_NGINX_IMAGE_TAG":          {service: "crater-nginx", repository: "bahmni/crater-nginx", digestInComposeRef: true},
	"BAHMNI_WEB_IMAGE_TAG":            {service: "bahmni-web", repository: "bahmni/bahmni-web", digestInComposeRef: true},
	"IMPLEMENTER_INTERFACE_IMAGE_TAG": {service: "implementer-interface", repository: "bahmni/implementer-interface", digestInComposeRef: true},
	"REPORTS_IMAGE_TAG":               {service: "reports", repository: "bahmni/reports", digestInComposeRef: true},
	"PATIENT_DOCUMENTS_TAG":           {service: "patient-documents", repository: "bahmni/patient-documents", digestInComposeRef: true},
	"APPOINTMENTS_IMAGE_TAG":          {service: "appointments", repository: "bahmni/appointments", digestInComposeRef: true},
	"CRATER_ATOMFEED_IMAGE_TAG":       {service: "crater-atomfeed", repository: "bahmni/crater-atomfeed", digestInComposeRef: true},
}

func findImage(images Images, service string) string {
	for _, im := range images.Images {
		if im.Service == service {
			return im.Reference
		}
	}
	return ""
}
func quoteEnv(s string) string {
	return `"` + strings.ReplaceAll(strings.ReplaceAll(s, `\`, `\\`), `"`, `\"`) + `"`
}
func newSecret() string {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("fallback-%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(b)
}
func readEnv(path string) (map[string]string, error) {
	b, e := os.ReadFile(path)
	if e != nil {
		return nil, e
	}
	m := map[string]string{}
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if ok {
			m[strings.TrimSpace(k)] = strings.Trim(strings.TrimSpace(v), `"'`)
		}
	}
	return m, nil
}
