package qemu

import (
	"context"
	"flag"
	"fmt"
	"os"
	"strings"

	qemuv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-cloud/v1/qemu"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/reflect/protoreflect"
)

// Run executes QEMU reference commands through Scenario-to-Cloud's generated
// Connect service. Compute Manager remains the only provider owner.
func Run(client *Client, args []string) error {
	if len(args) == 0 {
		return printUsage()
	}
	switch args[0] {
	case "acquire":
		return runAcquire(client, args[1:])
	case "get":
		return runGet(client, args[1:])
	case "release":
		return runRelease(client, args[1:])
	case "help", "-h", "--help":
		return printUsage()
	default:
		return fmt.Errorf("unknown subcommand: %s\n\nRun 'scenario-to-cloud qemu help' for usage", args[0])
	}
}

func printUsage() error {
	fmt.Fprintln(os.Stdout, `Usage: scenario-to-cloud qemu <command> [flags]

Commands:
  acquire   Acquire a disposable local-QEMU guest through Compute Manager
  get       Resolve one Compute Manager-owned QEMU instance reference
  release   Release the exact manager-owned disposable instance`)
	return nil
}

func runAcquire(client *Client, args []string) error {
	fs := flag.NewFlagSet("qemu acquire", flag.ContinueOnError)
	idempotencyKey := fs.String("idempotency-key", "", "Stable idempotency key for this QEMU request")
	region := fs.String("region", "local", "QEMU region (local)")
	size := fs.String("size", "", "QEMU profile size")
	image := fs.String("image", "", "Exact local image path recorded in qemu-images.json")
	lifetime := fs.Int64("lifetime-seconds", 0, "Positive maximum guest lifetime")
	memory := fs.String("memory", "", "Guest memory in MiB")
	cpus := fs.Int("cpus", 0, "Guest vCPU count")
	sshUser := fs.String("ssh-user", "vrooli", "Non-root guest account")
	sshPort := fs.Int("ssh-port", 22, "Guest SSH port (0 disables SSH forwarding)")
	profile := fs.String("profile", "", "Supported profile: headless-linux or desktop-linux")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return fmt.Errorf("unexpected positional arguments: %s", strings.Join(fs.Args(), " "))
	}
	if strings.TrimSpace(*idempotencyKey) == "" || strings.TrimSpace(*image) == "" || *lifetime <= 0 ||
		(*profile != "headless-linux" && *profile != "desktop-linux") || *size != *profile || *region != "local" ||
		strings.TrimSpace(*memory) == "" || *cpus <= 0 || strings.TrimSpace(*sshUser) == "" || *sshPort < 0 || *sshPort > 65535 {
		return fmt.Errorf("idempotency-key, local region, size/profile, image, positive lifetime, memory, cpus, SSH user and SSH port from 0 to 65535 are required")
	}
	result, err := client.Acquire(context.Background(), &qemuv1.AcquireRequest{
		IdempotencyKey: *idempotencyKey, Region: *region, Size: *size, Image: *image,
		LifetimeSeconds: *lifetime, Memory: *memory, Cpus: int32(*cpus),
		SshUser: *sshUser, SshPort: int32(*sshPort), Profile: *profile,
	})
	if err != nil {
		return err
	}
	return printProtoJSON(result)
}

func runGet(client *Client, args []string) error {
	fs := flag.NewFlagSet("qemu get", flag.ContinueOnError)
	id := fs.String("instance-id", "", "Compute Manager instance ID")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 || strings.TrimSpace(*id) == "" {
		return fmt.Errorf("usage: scenario-to-cloud qemu get --instance-id <id>")
	}
	result, err := client.Get(context.Background(), strings.TrimSpace(*id))
	if err != nil {
		return err
	}
	return printProtoJSON(result)
}

func runRelease(client *Client, args []string) error {
	fs := flag.NewFlagSet("qemu release", flag.ContinueOnError)
	id := fs.String("instance-id", "", "Exact Compute Manager instance ID")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 || strings.TrimSpace(*id) == "" {
		return fmt.Errorf("usage: scenario-to-cloud qemu release --instance-id <id>")
	}
	result, err := client.Release(context.Background(), strings.TrimSpace(*id))
	if err != nil {
		return err
	}
	return printProtoJSON(result)
}

func printProtoJSON(message interface{ ProtoReflect() protoreflect.Message }) error {
	encoded, err := (protojson.MarshalOptions{UseProtoNames: true}).Marshal(message)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(os.Stdout, string(encoded))
	return err
}
