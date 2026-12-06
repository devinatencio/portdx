package hint

import (
	"strings"
	"testing"

	"portdx/internal/model"
)

func TestDetectDockerProxy(t *testing.T) {
	cases := []struct {
		cmd  string
		want string
	}{
		{
			"/usr/bin/docker-proxy -proto tcp -host-ip 0.0.0.0 -host-port 8080 -container-ip 172.17.0.2 -container-port 80",
			"172.17.0.2:80",
		},
		{
			"docker-proxy -container-ip=10.0.0.5 -container-port=5432",
			"10.0.0.5:5432",
		},
		{
			"docker-proxy -proto tcp",
			"",
		},
	}
	for _, tc := range cases {
		got := DetectProcess(tc.cmd)
		if !strings.Contains(got, "docker-proxy") {
			t.Errorf("DetectProcess(%q) = %q, want a docker-proxy hint", tc.cmd, got)
		}
		if tc.want != "" && !strings.Contains(got, tc.want) {
			t.Errorf("DetectProcess(%q) = %q, want target %s", tc.cmd, got, tc.want)
		}
	}
}

func TestDetectKnownForwarders(t *testing.T) {
	cases := []struct {
		cmd  string
		want string
	}{
		{"rootlessport -config /run/user/1000/rootlessport.json", "rootlessport"},
		{"rootlesskit --net=slirp4netns --port-driver=builtin", "rootless"},
		{"slirp4netns --configure --mtu=65520 1234", "rootless"},
		{"kubectl port-forward svc/api 8080:80", "kubectl"},
		{"/Applications/Docker.app/Contents/MacOS/com.docker.backend -watchdog", "Docker Desktop"},
		{"vpnkit --port 1234", "Docker Desktop"},
		{"ssh -N -L 3000:localhost:3000 dev@example.com", "SSH"},
		{"ssh -R 8080:localhost:80 dev@example.com", "SSH"},
		{"ssh -D 1080 dev@example.com", "SSH"},
	}
	for _, tc := range cases {
		got := DetectProcess(tc.cmd)
		if !strings.Contains(got, tc.want) {
			t.Errorf("DetectProcess(%q) = %q, want a hint containing %q", tc.cmd, got, tc.want)
		}
	}
}

func TestNoHintForOrdinaryProcesses(t *testing.T) {
	cases := []string{
		"node /Users/dev/app/node_modules/.bin/vite --port 3000",
		"nginx: worker process",
		"postgres -D /var/lib/postgresql/data",
		"ssh -l dev example.com",    // username flag, not forwarding
		"ssh dev@example.com",       // plain login
		"python3 -m http.server 80", // no forwarder
	}
	for _, cmd := range cases {
		if got := DetectProcess(cmd); got != "" {
			t.Errorf("DetectProcess(%q) = %q, want no hint", cmd, got)
		}
	}
}

func TestApplyPicksAnyProcess(t *testing.T) {
	b := model.Binding{
		Processes: []model.Process{
			{Cmd: "nginx: worker process"},
			{Cmd: "docker-proxy -container-ip 172.18.0.3 -container-port 443"},
		},
	}
	out := Apply([]model.Binding{b})
	if !strings.Contains(out[0].Hint, "172.18.0.3:443") {
		t.Errorf("Hint = %q, want docker-proxy target", out[0].Hint)
	}
}

func TestApplyNoProcesses(t *testing.T) {
	out := Apply([]model.Binding{{}})
	if out[0].Hint != "" {
		t.Errorf("Hint = %q, want empty", out[0].Hint)
	}
}
