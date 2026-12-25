// Package docker wraps the Docker CLI for the dashboard and catalog.
package docker

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"tash.dev/tash/internal/execx"
	"tash.dev/tash/internal/platform"
)

// Seams used by tests to simulate Docker CLI failures, timeouts, malformed
// output and missing binaries without depending on Docker being installed.
var (
	findBinary  = FindBinary
	runCommand  = execx.Run
	whichBinary = platform.Which
)

type Container struct {
	ID      string            `json:"id"`
	Name    string            `json:"name"`
	Image   string            `json:"image"`
	State   string            `json:"state"`
	Status  string            `json:"status"`
	Ports   string            `json:"ports,omitempty"`
	Created string            `json:"created,omitempty"`
	Labels  map[string]string `json:"labels,omitempty"`
	Project string            `json:"project,omitempty"`
	Service string            `json:"service,omitempty"`
	App     string            `json:"app,omitempty"`
	Managed bool              `json:"managed,omitempty"`
	Running bool              `json:"running"`
}

type Image struct {
	ID         string `json:"id"`
	Repository string `json:"repository"`
	Tag        string `json:"tag"`
	Size       string `json:"size"`
	Created    string `json:"created"`
	Containers string `json:"containers,omitempty"`
}

type Stack struct {
	Name    string `json:"name"`
	Status  string `json:"status"`
	Config  string `json:"config,omitempty"`
	Running int    `json:"running"`
	Total   int    `json:"total"`
	Managed bool   `json:"managed,omitempty"`
}

type Status struct {
	Installed      bool        `json:"installed"`
	Binary         string      `json:"binary,omitempty"`
	Daemon         bool        `json:"daemon"`
	Version        string      `json:"version,omitempty"`
	Compose        bool        `json:"compose"`
	ComposeVersion string      `json:"compose_version,omitempty"`
	ComposeMode    string      `json:"compose_mode,omitempty"` // plugin or standalone
	Context        string      `json:"context,omitempty"`
	Containers     []Container `json:"containers,omitempty"`
	Images         []Image     `json:"images,omitempty"`
	Stacks         []Stack     `json:"stacks,omitempty"`
	Err            string      `json:"err,omitempty"`
}

func (s Status) RunningCount() int {
	n := 0
	for _, c := range s.Containers {
		if c.Running {
			n++
		}
	}
	return n
}

func (s Status) Hint() string {
	if !s.Installed {
		return "Docker is not installed. Open the Catalog to install it."
	}
	if !s.Daemon {
		switch platform.Current() {
		case "windows":
			return "Docker Desktop is not running. Start it from the Start menu."
		case "darwin":
			return "Docker is not running. Start Docker Desktop or `colima start`."
		default:
			return "Docker daemon is not running. Try `sudo systemctl start docker`."
		}
	}
	if !s.Compose {
		return "Docker Compose v2 is missing. Install the compose plugin to use catalog apps."
	}
	return ""
}

// FindBinary locates the docker CLI.
func FindBinary() string {
	candidates := []string{"docker"}
	switch platform.Current() {
	case "windows":
		candidates = append(candidates,
			`C:\Program Files\Docker\Docker\resources\bin\docker.exe`,
			"docker.exe")
	case "darwin":
		candidates = append(candidates,
			"/usr/local/bin/docker",
			"/opt/homebrew/bin/docker",
			"~/.docker/bin/docker")
	default:
		candidates = append(candidates,
			"/usr/bin/docker",
			"/usr/local/bin/docker",
			"/snap/bin/docker")
	}
	return platform.Which(candidates...)
}

// ComposeCommand detects a Compose v2 plugin or standalone docker-compose.
func ComposeCommand(ctx context.Context, dockerBin string) (bin string, prefix []string, version string, mode string, ok bool) {
	if dockerBin == "" {
		dockerBin = findBinary()
	}
	if dockerBin != "" {
		res := runCommand(ctx, 3*time.Second, dockerBin, "compose", "version", "--short")
		if res.OK() {
			v := strings.TrimSpace(res.Stdout)
			if v == "" {
				v = strings.TrimSpace(res.Output())
			}
			return dockerBin, []string{"compose"}, v, "plugin", true
		}
	}
	if alt := whichBinary("docker-compose", "/usr/local/bin/docker-compose", "/usr/bin/docker-compose"); alt != "" {
		res := runCommand(ctx, 3*time.Second, alt, "version", "--short")
		if res.OK() {
			return alt, nil, strings.TrimSpace(res.Stdout), "standalone", true
		}
	}
	return dockerBin, nil, "", "", false
}

// Collect gathers docker state. It is intentionally tolerant: Docker being
// absent or asleep is a normal dashboard state, not an error dialog.
func Collect(ctx context.Context, timeout time.Duration) Status {
	if timeout <= 0 {
		timeout = 7 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	bin := findBinary()
	st := Status{Binary: bin, Installed: bin != ""}
	if bin == "" {
		st.Err = "docker is not installed"
		return st
	}
	ver := runCommand(ctx, 3*time.Second, bin, "version", "--format", "{{.Server.Version}}")
	if !ver.OK() {
		st.Err = ver.Summary()
		return st
	}
	st.Daemon = true
	st.Version = strings.TrimSpace(ver.Stdout)
	if st.Version == "" {
		st.Version = strings.TrimSpace(ver.Output())
	}

	var wg sync.WaitGroup
	var psRes, imgRes, ctxRes execx.Result
	var composeBin string
	var composePrefix []string
	var composeVer, composeMode string
	var composeOK bool

	wg.Add(4)
	go func() {
		defer wg.Done()
		psRes = runCommand(ctx, 4*time.Second, bin, "ps", "-a", "--format", "{{json .}}")
	}()
	go func() {
		defer wg.Done()
		imgRes = runCommand(ctx, 4*time.Second, bin, "images", "--format", "{{json .}}")
	}()
	go func() {
		defer wg.Done()
		ctxRes = runCommand(ctx, 2*time.Second, bin, "context", "show")
	}()
	go func() {
		defer wg.Done()
		composeBin, composePrefix, composeVer, composeMode, composeOK = ComposeCommand(ctx, bin)
	}()
	wg.Wait()

	st.Compose = composeOK
	st.ComposeVersion = composeVer
	st.ComposeMode = composeMode
	st.Context = strings.TrimSpace(ctxRes.Stdout)
	if psRes.OK() {
		st.Containers = parseContainers(psRes.Stdout)
	}
	if imgRes.OK() {
		st.Images = parseImages(imgRes.Stdout)
	}
	if composeOK {
		res := runCommand(ctx, 4*time.Second, composeBin, append(composePrefix, "ls", "--format", "json")...)
		if res.OK() {
			st.Stacks = parseStacks(res.Stdout)
		}
	}
	if len(st.Stacks) == 0 {
		st.Stacks = deriveStacks(st.Containers)
	}
	return st
}

func parseContainers(out string) []Container {
	var list []Container
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var raw struct {
			ID         string `json:"ID"`
			Names      string `json:"Names"`
			Image      string `json:"Image"`
			State      string `json:"State"`
			Status     string `json:"Status"`
			Ports      string `json:"Ports"`
			CreatedAt  string `json:"CreatedAt"`
			Labels     string `json:"Labels"`
			RunningFor string `json:"RunningFor"`
		}
		if err := json.Unmarshal([]byte(line), &raw); err != nil {
			continue
		}
		labels := parseLabels(raw.Labels)
		c := Container{
			ID:      raw.ID,
			Name:    strings.TrimPrefix(strings.TrimSpace(raw.Names), "/"),
			Image:   raw.Image,
			State:   strings.ToLower(raw.State),
			Status:  raw.Status,
			Ports:   raw.Ports,
			Created: raw.CreatedAt,
			Labels:  labels,
			Running: strings.EqualFold(raw.State, "running"),
			Project: labels["com.docker.compose.project"],
			Service: labels["com.docker.compose.service"],
			App:     labels["tash.app"],
			Managed: labels["tash.managed"] == "true",
		}
		if c.Name == "" {
			c.Name = c.ID
		}
		list = append(list, c)
	}
	sort.SliceStable(list, func(i, j int) bool {
		if list[i].Running != list[j].Running {
			return list[i].Running
		}
		return strings.ToLower(list[i].Name) < strings.ToLower(list[j].Name)
	})
	return list
}

func parseLabels(s string) map[string]string {
	out := map[string]string{}
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		k, v, ok := strings.Cut(part, "=")
		if !ok {
			continue
		}
		out[strings.TrimSpace(k)] = strings.TrimSpace(v)
	}
	return out
}

func parseImages(out string) []Image {
	var list []Image
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var raw struct {
			ID           string `json:"ID"`
			Repository   string `json:"Repository"`
			Tag          string `json:"Tag"`
			Size         string `json:"Size"`
			CreatedAt    string `json:"CreatedAt"`
			CreatedSince string `json:"CreatedSince"`
			Containers   string `json:"Containers"`
		}
		if err := json.Unmarshal([]byte(line), &raw); err != nil {
			continue
		}
		created := raw.CreatedSince
		if created == "" {
			created = raw.CreatedAt
		}
		list = append(list, Image{
			ID: raw.ID, Repository: raw.Repository, Tag: raw.Tag,
			Size: raw.Size, Created: created, Containers: raw.Containers,
		})
	}
	sort.SliceStable(list, func(i, j int) bool {
		if list[i].Repository == list[j].Repository {
			return list[i].Tag < list[j].Tag
		}
		return strings.ToLower(list[i].Repository) < strings.ToLower(list[j].Repository)
	})
	return list
}

func parseStacks(out string) []Stack {
	var raw []struct {
		Name        string `json:"Name"`
		Status      string `json:"Status"`
		ConfigFiles string `json:"ConfigFiles"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &raw); err != nil {
		return nil
	}
	var list []Stack
	for _, s := range raw {
		list = append(list, Stack{
			Name: s.Name, Status: s.Status, Config: s.ConfigFiles,
			Managed: strings.HasPrefix(s.Name, "tash-"),
		})
	}
	sort.SliceStable(list, func(i, j int) bool { return list[i].Name < list[j].Name })
	return list
}

func deriveStacks(containers []Container) []Stack {
	byName := map[string]*Stack{}
	for _, c := range containers {
		if c.Project == "" {
			continue
		}
		s, ok := byName[c.Project]
		if !ok {
			s = &Stack{Name: c.Project, Managed: strings.HasPrefix(c.Project, "tash-")}
			byName[c.Project] = s
		}
		s.Total++
		if c.Running {
			s.Running++
		}
	}
	var list []Stack
	for _, s := range byName {
		s.Status = fmt.Sprintf("running(%d)", s.Running)
		if s.Running == 0 {
			s.Status = "exited"
		}
		list = append(list, *s)
	}
	sort.SliceStable(list, func(i, j int) bool { return list[i].Name < list[j].Name })
	return list
}

func action(ctx context.Context, bin string, timeout time.Duration, args ...string) execx.Result {
	return runCommand(ctx, timeout, bin, args...)
}

func Start(ctx context.Context, id string) execx.Result {
	return action(ctx, findBinary(), 60*time.Second, "start", id)
}

func Stop(ctx context.Context, id string) execx.Result {
	return action(ctx, findBinary(), 45*time.Second, "stop", id)
}

func Restart(ctx context.Context, id string) execx.Result {
	return action(ctx, findBinary(), 60*time.Second, "restart", id)
}

func Remove(ctx context.Context, id string) execx.Result {
	return action(ctx, findBinary(), 45*time.Second, "rm", "-f", id)
}

func RemoveImage(ctx context.Context, id string) execx.Result {
	return action(ctx, findBinary(), 60*time.Second, "rmi", id)
}

func Logs(ctx context.Context, id string, lines int) execx.Result {
	if lines <= 0 {
		lines = 250
	}
	return action(ctx, findBinary(), 12*time.Second, "logs", "--tail", fmt.Sprintf("%d", lines), id)
}
