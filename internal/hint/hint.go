// Package hint recognizes processes that forward a port rather than serve it.
//
// A port published by Docker/Podman often belongs to a host-side proxy
// (docker-proxy, rootlessport, kubectl port-forward, ...), not to the service
// the user cares about. The hint makes that explicit so killing the listener
// is not mistaken for stopping the workload.
package hint

import (
	"path/filepath"
	"strings"

	"portdx/internal/model"
)

// Apply sets Binding.Hint for bindings owned by a known forwarder.
func Apply(bindings []model.Binding) []model.Binding {
	for i := range bindings {
		bindings[i].Hint = detect(bindings[i])
	}
	return bindings
}

func detect(b model.Binding) string {
	for _, p := range b.Processes {
		if h := DetectProcess(p.Cmd); h != "" {
			return h
		}
	}
	return ""
}

// DetectProcess returns a human-readable forwarding hint for a command line,
// or "" when the process does not look like a forwarder.
func DetectProcess(cmd string) string {
	lower := strings.ToLower(cmd)

	switch {
	case strings.Contains(lower, "docker-proxy"):
		if target := dockerProxyTarget(cmd); target != "" {
			return "forwarded by docker-proxy to " + target + " (listener is inside the container)"
		}
		return "forwarded by docker-proxy (listener is inside the container)"

	case strings.Contains(lower, "rootlessport"):
		return "forwarded by rootlessport (listener is inside the container)"

	case strings.Contains(lower, "rootlesskit"), strings.Contains(lower, "slirp4netns"):
		return "forwarded by rootless container networking (listener is inside the container/VM)"

	case strings.Contains(lower, "kubectl") && strings.Contains(lower, "port-forward"):
		return "kubectl port-forward tunnel (listener is inside the cluster)"

	case strings.Contains(lower, "com.docker.backend"), strings.Contains(lower, "vpnkit"):
		return "Docker Desktop port forwarder (listener is inside the Docker VM)"

	case isSSHForward(cmd):
		return "SSH port forward (listener is on the remote host)"
	}

	return ""
}

// dockerProxyTarget extracts "-container-ip" and "-container-port" from a
// docker-proxy command line, accepting both "-flag value" and "-flag=value".
func dockerProxyTarget(cmd string) string {
	fields := strings.Fields(cmd)
	var ip, port string

	for i := 0; i < len(fields); i++ {
		arg := fields[i]
		switch {
		case arg == "-container-ip" || arg == "--container-ip":
			if i+1 < len(fields) {
				ip = fields[i+1]
			}
		case strings.HasPrefix(arg, "-container-ip="):
			ip = strings.TrimPrefix(arg, "-container-ip=")
		case strings.HasPrefix(arg, "--container-ip="):
			ip = strings.TrimPrefix(arg, "--container-ip=")
		case arg == "-container-port" || arg == "--container-port":
			if i+1 < len(fields) {
				port = fields[i+1]
			}
		case strings.HasPrefix(arg, "-container-port="):
			port = strings.TrimPrefix(arg, "-container-port=")
		case strings.HasPrefix(arg, "--container-port="):
			port = strings.TrimPrefix(arg, "--container-port=")
		}
	}

	switch {
	case ip != "" && port != "":
		return ip + ":" + port
	case ip != "":
		return ip
	case port != "":
		return ":" + port
	}
	return ""
}

func isSSHForward(cmd string) bool {
	fields := strings.Fields(cmd)
	if len(fields) == 0 {
		return false
	}
	if base := filepath.Base(fields[0]); base != "ssh" {
		return false
	}
	for _, arg := range fields[1:] {
		// Only local/remote/dynamic forwarding flags, not -l <user>.
		if arg == "-L" || arg == "-R" || arg == "-D" ||
			strings.HasPrefix(arg, "-L") || strings.HasPrefix(arg, "-R") || strings.HasPrefix(arg, "-D") {
			return true
		}
	}
	return false
}
