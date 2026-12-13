package openemr

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func (o *Owner) Start(ctx context.Context, id, version string) (Receipt, error) {
	var result Receipt
	err := o.withAdmission(ctx, "start-"+id, func(opCtx context.Context) error { var e error; result, e = o.start(opCtx, id, version); return e })
	return result, err
}

func (o *Owner) start(ctx context.Context, id, version string) (Receipt, error) {
	p, err := o.paths(id)
	if err != nil {
		return Receipt{}, err
	}
	image, err := o.image(version)
	if err != nil {
		return Receipt{}, err
	}
	for _, im := range []string{o.Images.Database, image} {
		if _, e := o.runner().Run(ctx, "image", "inspect", im); e != nil {
			return Receipt{}, ErrImageMissing
		}
	}
	if err = o.ensureDirs(p); err != nil {
		return Receipt{}, err
	}
	secretBytes, err := o.ensureSecret(p, id)
	if err != nil {
		return Receipt{}, err
	}
	_ = secretBytes
	network, db, app := o.names(id)
	if err = o.ensureNetwork(ctx, network, id); err != nil {
		return Receipt{}, err
	}
	if err = o.ensureDatabase(ctx, db, network, id, p); err != nil {
		return Receipt{}, err
	}
	if err = o.waitDatabaseReady(ctx, id); err != nil {
		return Receipt{}, err
	}
	if err = o.prepareFreshSite(ctx, image, p); err != nil {
		return Receipt{}, err
	}
	if err = o.ensureApp(ctx, app, network, id, version, image, p); err != nil {
		return Receipt{}, err
	}
	return o.waitReady(ctx, id, version)
}

func (o *Owner) prepareFreshSite(ctx context.Context, image string, p paths) error {
	if _, err := os.Stat(filepath.Join(p.Site, "default", "sqlconf.php")); err == nil {
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	entries, err := os.ReadDir(p.Site)
	if err != nil {
		return err
	}
	if len(entries) != 0 {
		return errors.New("OpenEMR site has partial unconfigured data; refusing to seed over it")
	}
	// A Docker named-volume mount is populated from the image's `sites`
	// directory on first use. This resource uses an explicit per-instance host
	// path instead, so reproduce that copy-up before first-run auto-configuration.
	// Seed the image's marker to avoid 8.4.1 treating a clean install as an
	// upgrade before sqlconf.php has been generated.
	_, err = o.runner().Run(ctx, "run", "--rm", "--network", "none", "--mount", "type=bind,src="+p.Site+",dst=/target", "--entrypoint", "/bin/sh", image, "-c", "cp -a /var/www/localhost/htdocs/openemr/sites/. /target/ && cp /root/docker-version /target/default/docker-version")
	if err != nil {
		return fmt.Errorf("prepare fresh OpenEMR site marker: %w", err)
	}
	return nil
}

func (o *Owner) waitDatabaseReady(ctx context.Context, id string) error {
	_, name, _ := o.names(id)
	deadline := time.Now().Add(3 * time.Minute)
	for time.Now().Before(deadline) {
		c, ok, err := o.inspect(ctx, name)
		if err != nil {
			return err
		}
		if !ok {
			return errors.New("OpenEMR MariaDB container disappeared during startup")
		}
		if !owns(c, id, "database") {
			return ErrForeignObject
		}
		if c.State.Status != "running" {
			return fmt.Errorf("OpenEMR MariaDB exited during startup (%s)", c.State.Status)
		}
		if c.State.Health.Status == "healthy" {
			return nil
		}
		if c.State.Health.Status == "unhealthy" {
			return errors.New("OpenEMR MariaDB health check failed")
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(o.interval()):
		}
	}
	return fmt.Errorf("OpenEMR MariaDB for instance %q did not become healthy before timeout", id)
}
func (o *Owner) ensureNetwork(ctx context.Context, name, id string) error {
	out, err := o.runner().Run(ctx, "network", "inspect", name)
	if err == nil {
		var rows []struct {
			Labels map[string]string `json:"Labels"`
		}
		if json.Unmarshal(out, &rows) != nil || len(rows) == 0 || rows[0].Labels[labelResource] != "openemr" || rows[0].Labels[labelInstance] != id {
			return ErrForeignObject
		}
		return nil
	}
	_, err = o.runner().Run(ctx, "network", "create", "--label", labelResource+"=openemr", "--label", labelInstance+"="+id, "--internal", name)
	if err != nil {
		return fmt.Errorf("create isolated OpenEMR network: %w", err)
	}
	return nil
}
func (o *Owner) inspect(ctx context.Context, name string) (container, bool, error) {
	out, err := o.runner().Run(ctx, "inspect", name)
	if err != nil {
		msg := strings.ToLower(err.Error())
		if strings.Contains(msg, "no such object") || strings.Contains(msg, "no such container") {
			return container{}, false, nil
		}
		return container{}, false, err
	}
	var rows []container
	if json.Unmarshal(out, &rows) != nil || len(rows) == 0 {
		return container{}, false, errors.New("Docker returned invalid OpenEMR container inspect data")
	}
	return rows[0], true, nil
}
func owns(c container, id, kind string) bool {
	return c.Config.Labels[labelResource] == "openemr" && c.Config.Labels[labelInstance] == id && c.Config.Labels[labelKind] == kind
}
func (o *Owner) ensureDatabase(ctx context.Context, name, network, id string, p paths) error {
	c, exists, err := o.inspect(ctx, name)
	if err != nil {
		return err
	}
	if exists {
		if !owns(c, id, "database") {
			return ErrForeignObject
		}
		if c.State.Status != "running" {
			_, err = o.runner().Run(ctx, "start", name)
		}
		return err
	}
	dbHealth := `MYSQL_PWD="$MARIADB_ROOT_PASSWORD" mariadb --protocol=tcp --host=127.0.0.1 --user=root --batch --skip-column-names -e "select 1 from information_schema.ENGINES WHERE engine='innodb' AND support in ('YES','DEFAULT','ENABLED')"`
	args := []string{"run", "--detach", "--name", name, "--restart", "no", "--network", network, "--network-alias", "db", "--network-alias", "mysql", "--label", labelResource + "=openemr", "--label", labelInstance + "=" + id, "--label", labelKind + "=database", "--env-file", p.Secret, "--env", "MARIADB_AUTO_UPGRADE=1", "--mount", "type=bind,src=" + p.Database + ",dst=/var/lib/mysql", "--health-cmd", dbHealth, "--health-start-period", "1m", "--health-interval", "1m", "--health-timeout", "10s", "--health-retries", "3", o.Images.Database, "mariadbd", "--character-set-server=utf8mb4"}
	_, err = o.runner().Run(ctx, args...)
	if err != nil {
		return fmt.Errorf("start owned MariaDB instance: %w", err)
	}
	return nil
}
func (o *Owner) ensureApp(ctx context.Context, name, network, id, version, image string, p paths) error {
	c, exists, err := o.inspect(ctx, name)
	if err != nil {
		return err
	}
	if exists {
		if !owns(c, id, "application") {
			return ErrForeignObject
		}
		if c.Config.Image != image {
			return fmt.Errorf("OpenEMR image does not match requested version %s; run upgrade explicitly", version)
		}
	}
	if exists {
		if c.State.Status != "running" {
			_, err = o.runner().Run(ctx, "start", name)
		}
		return err
	}
	args := []string{"run", "--detach", "--name", name, "--restart", "no", "--network", network, "--label", labelResource + "=openemr", "--label", labelInstance + "=" + id, "--label", labelKind + "=application", "--env-file", p.Secret, "--mount", "type=bind,src=" + p.Site + ",dst=/var/www/localhost/htdocs/openemr/sites", "--health-cmd", "/usr/bin/curl --fail --insecure --location --show-error --silent https://localhost/meta/health/readyz", "--health-start-period", "3m", "--health-interval", "30s", "--health-timeout", "5s", "--health-retries", "6", image}
	_, err = o.runner().Run(ctx, args...)
	if err != nil {
		return fmt.Errorf("start owned OpenEMR container: %w", err)
	}
	return nil
}

func (o *Owner) waitReady(ctx context.Context, id, version string) (Receipt, error) {
	deadline := time.Now().Add(4 * time.Minute)
	for time.Now().Before(deadline) {
		r, err := o.Status(ctx, id)
		if err == nil {
			if r.Web == "healthy" {
				r.Status = "healthy"
				r.Version = version
				return r, nil
			}
			if r.Web == "unhealthy" || r.Web == "exited" {
				return Receipt{}, fmt.Errorf("OpenEMR application container exited before readiness (%s)", r.Web)
			}
		}
		select {
		case <-ctx.Done():
			return Receipt{}, ctx.Err()
		case <-time.After(o.interval()):
		}
	}
	return Receipt{}, fmt.Errorf("OpenEMR instance %q did not become ready before timeout", id)
}
func (o *Owner) interval() time.Duration {
	if o.PollEvery > 0 {
		return o.PollEvery
	}
	return time.Second
}
func (o *Owner) Status(ctx context.Context, id string) (Receipt, error) {
	if !instancePattern.MatchString(id) {
		return Receipt{}, ErrInvalidInstance
	}
	_, dbName, appName := o.names(id)
	db, dbok, err := o.inspect(ctx, dbName)
	if err != nil {
		return Receipt{}, err
	}
	app, appok, err := o.inspect(ctx, appName)
	if err != nil {
		return Receipt{}, err
	}
	r := Receipt{InstanceID: id, Status: "stopped", Database: "absent", Web: "absent"}
	if dbok {
		if !owns(db, id, "database") {
			return Receipt{}, ErrForeignObject
		}
		r.Database = db.State.Status
		if db.State.Health.Status != "" {
			r.Database = db.State.Health.Status
		}
	}
	if appok {
		if !owns(app, id, "application") {
			return Receipt{}, ErrForeignObject
		}
		r.Web = app.State.Status
		if app.State.Health.Status != "" {
			r.Web = app.State.Health.Status
		}
		httpPort, httpsPort := 0, 0
		for _, ports := range app.NetworkSettings.Ports {
			for _, p := range ports {
				if p.PublicPort > 0 && p.IP == "127.0.0.1" {
					if p.PrivatePort == 80 {
						httpPort = p.PublicPort
					}
					if p.PrivatePort == 443 {
						httpsPort = p.PublicPort
					}
				}
			}
		}
		if httpsPort > 0 {
			r.URL = fmt.Sprintf("https://127.0.0.1:%d", httpsPort)
		} else if httpPort > 0 {
			r.URL = fmt.Sprintf("http://127.0.0.1:%d", httpPort)
		} else {
			for _, network := range app.NetworkSettings.Networks {
				if network.IPAddress != "" {
					r.URL = "http://" + network.IPAddress
					break
				}
			}
		}
		if app.State.Status == "running" && r.URL != "" {
			healthURL := r.URL
			if strings.HasPrefix(healthURL, "http://") && httpsPort == 0 {
				healthURL = "https://" + strings.TrimPrefix(healthURL, "http://")
			}
			resp, err := o.client().Get(healthURL + "/meta/health/readyz")
			if err == nil {
				io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
				resp.Body.Close()
				if resp.StatusCode >= 200 && resp.StatusCode < 300 {
					r.Web = "healthy"
				}
			}
		}
	}
	if r.Database == "absent" && r.Web == "absent" {
		return r, nil
	}
	if dbok && appok && db.State.Status != "running" && app.State.Status != "running" {
		r.Status = "stopped"
		return r, nil
	}
	if r.Web == "healthy" && r.Database == "healthy" {
		r.Status = "healthy"
	} else {
		r.Status = "starting"
	}
	return r, nil
}
func (o *Owner) Stop(ctx context.Context, id string) (Receipt, error) {
	if !instancePattern.MatchString(id) {
		return Receipt{}, ErrInvalidInstance
	}
	_, db, app := o.names(id)
	for _, x := range []struct{ name, kind string }{{app, "application"}, {db, "database"}} {
		c, ok, err := o.inspect(ctx, x.name)
		if err != nil {
			return Receipt{}, err
		}
		if !ok {
			continue
		}
		if !owns(c, id, x.kind) {
			return Receipt{}, ErrForeignObject
		}
		if c.State.Status == "running" {
			if _, err = o.runner().Run(ctx, "stop", "--time", "15", x.name); err != nil {
				return Receipt{}, err
			}
		}
	}
	return Receipt{InstanceID: id, Status: "stopped", Database: "stopped", Web: "stopped"}, nil
}

func (o *Owner) Logs(ctx context.Context, id, kind string, tail int) (string, error) {
	if !instancePattern.MatchString(id) {
		return "", ErrInvalidInstance
	}
	_, db, app := o.names(id)
	name := app
	if kind == "database" {
		name = db
	} else if kind != "application" {
		return "", errors.New("log target must be application or database")
	}
	c, ok, err := o.inspect(ctx, name)
	if err != nil {
		return "", err
	}
	if !ok {
		return "", errors.New("instance container not found")
	}
	if !owns(c, id, kind) {
		return "", ErrForeignObject
	}
	if tail < 1 {
		tail = 100
	}
	if tail > 500 {
		tail = 500
	}
	out, err := o.runner().Run(ctx, "logs", "--tail", fmt.Sprint(tail), name)
	if err != nil {
		return "", err
	}
	return sanitizeLog(string(out)), nil
}
func sanitizeLog(s string) string {
	keys := []string{"MYSQL_ROOT_PASS=", "MYSQL_PASS=", "OE_PASS=", "MARIADB_ROOT_PASSWORD=", "MARIADB_PASSWORD="}
	lines := strings.Split(s, "\n")
	for index, line := range lines {
		for _, key := range keys {
			if i := strings.Index(line, key); i >= 0 {
				line = line[:i+len(key)] + "[redacted]"
			}
		}
		lines[index] = line
	}
	return strings.Join(lines, "\n")
}
