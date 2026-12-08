// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

// Package krmfake runs a native chart's rendered objects through its
// controller on the controller's in-memory fake of the vendor's API: the
// plan_on_fake tool of the controller repository's cmd/mcp, which is
// krm-rest-runtime's kindtest.RunManifest (docs/native.md, "Fake API").
// Nothing real is reached.
package krmfake

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os/exec"
	"sort"
	"strings"

	"sigs.k8s.io/yaml"
)

// AdoptID names a resource to take over, and ReconcilePolicy observe only
// reads one. The fake holds nothing to adopt or read, so StripAdopt drops
// both: the object is created and managed instead.
const (
	AdoptID         = "krm.hfl.dev/adopt-id"
	ReconcilePolicy = "krm.hfl.dev/reconcile-policy"
)

// Call is one request a controller made.
type Call struct {
	Method string `json:"method"`
	Path   string `json:"path"`
	Query  string `json:"query,omitempty"`
	Body   any    `json:"body,omitempty"`
	Status int    `json:"status"`
}

// Object is what the controller did with one object.
type Object struct {
	Kind    string `json:"kind"`
	Name    string `json:"name"`
	Ready   bool   `json:"ready"`
	Reason  string `json:"reason,omitempty"`
	Message string `json:"message,omitempty"`
	Create  []Call `json:"create"`
	Delete  []Call `json:"delete,omitempty"`
	Error   string `json:"error,omitempty"`
}

// Run is a plan: every object, created and then deleted.
type Run struct {
	Objects []Object `json:"objects"`
	Notes   []string `json:"notes,omitempty"`
}

// StripAdopt returns the manifest without AdoptID and ReconcilePolicy
// annotations.
func StripAdopt(manifest []byte) ([]byte, error) {
	var out bytes.Buffer
	for _, doc := range bytes.Split(manifest, []byte("\n---")) {
		var obj map[string]any
		if err := yaml.Unmarshal(doc, &obj); err != nil {
			return nil, err
		}
		if len(obj) == 0 {
			continue
		}
		if md, ok := obj["metadata"].(map[string]any); ok {
			if ann, ok := md["annotations"].(map[string]any); ok {
				delete(ann, AdoptID)
				delete(ann, ReconcilePolicy)
			}
		}
		b, err := yaml.Marshal(obj)
		if err != nil {
			return nil, err
		}
		out.WriteString("---\n")
		out.Write(b)
	}
	return out.Bytes(), nil
}

// Plan starts mcp (a controller repository's cmd/mcp, reading repo's
// config/crds), sends the manifest to plan_on_fake with delete, and returns
// the plan.
func Plan(mcp, repo string, manifest []byte) (*Run, error) {
	cmd := exec.Command(mcp, "--dir", repo)
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	outPipe, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	defer func() { _ = in.Close(); _ = cmd.Wait() }()
	out := bufio.NewReader(outPipe)
	send := func(m map[string]any) error {
		m["jsonrpc"] = "2.0"
		b, _ := json.Marshal(m)
		_, err := in.Write(append(b, '\n'))
		return err
	}
	recv := func(id int) (json.RawMessage, error) {
		for {
			line, err := out.ReadBytes('\n')
			if err != nil {
				if err == io.EOF {
					return nil, fmt.Errorf("%s exited: %s", mcp, strings.TrimSpace(stderr.String()))
				}
				return nil, err
			}
			var m struct {
				ID     *int            `json:"id"`
				Result json.RawMessage `json:"result"`
				Error  *struct {
					Message string `json:"message"`
				} `json:"error"`
			}
			if json.Unmarshal(line, &m) != nil || m.ID == nil || *m.ID != id {
				continue
			}
			if m.Error != nil {
				return nil, fmt.Errorf("%s", m.Error.Message)
			}
			return m.Result, nil
		}
	}
	if err := send(map[string]any{"id": 1, "method": "initialize", "params": map[string]any{
		"protocolVersion": "2025-06-18", "capabilities": map[string]any{},
		"clientInfo": map[string]any{"name": "catalogtool", "version": "0"}}}); err != nil {
		return nil, err
	}
	if _, err := recv(1); err != nil {
		return nil, fmt.Errorf("initialize: %w", err)
	}
	if err := send(map[string]any{"method": "notifications/initialized"}); err != nil {
		return nil, err
	}
	if err := send(map[string]any{"id": 2, "method": "tools/call", "params": map[string]any{
		"name": "plan_on_fake", "arguments": map[string]any{"manifest": string(manifest), "delete": true}}}); err != nil {
		return nil, err
	}
	res, err := recv(2)
	if err != nil {
		return nil, fmt.Errorf("plan_on_fake: %w", err)
	}
	var r struct {
		IsError    bool `json:"isError"`
		Structured *Run `json:"structuredContent"`
		Content    []struct {
			Text string `json:"text"`
		} `json:"content"`
	}
	if err := json.Unmarshal(res, &r); err != nil {
		return nil, err
	}
	if r.IsError || r.Structured == nil {
		var msg []string
		for _, c := range r.Content {
			msg = append(msg, c.Text)
		}
		return nil, fmt.Errorf("plan_on_fake: %s", strings.Join(msg, "; "))
	}
	return r.Structured, nil
}

// Problems lists what went wrong: an object not Ready after the passes, an
// error, a call the fake refused. A read's 404 is not one (a settings or
// upsert kind reads before it writes), nor a delete's (it is done).
func Problems(r *Run) []string {
	var out []string
	for _, o := range r.Objects {
		id := o.Kind + " " + o.Name
		if !o.Ready {
			out = append(out, fmt.Sprintf("%s: not Ready (%s: %s)", id, o.Reason, o.Message))
		}
		if o.Error != "" {
			out = append(out, fmt.Sprintf("%s: %s", id, o.Error))
		}
		for _, c := range o.Create {
			if c.Status >= 400 && !(c.Method == "GET" && c.Status == 404) {
				out = append(out, fmt.Sprintf("%s: %s %s answered %d", id, c.Method, c.Path, c.Status))
			}
		}
		for _, c := range o.Delete {
			if c.Status >= 400 && c.Status != 404 {
				out = append(out, fmt.Sprintf("%s: delete %s %s answered %d", id, c.Method, c.Path, c.Status))
			}
		}
	}
	return out
}

// Golden is the plan as kept in tests/golden/<case>.fake.yaml: each
// object's calls, in a stable order, without statuses or timestamps.
func Golden(r *Run) ([]byte, error) {
	type call struct {
		Method string `json:"method"`
		Path   string `json:"path"`
		Query  string `json:"query,omitempty"`
		Body   any    `json:"body,omitempty"`
	}
	type obj struct {
		Kind   string `json:"kind"`
		Name   string `json:"name"`
		Create []call `json:"create"`
		Delete []call `json:"delete,omitempty"`
	}
	conv := func(cs []Call) []call {
		out := make([]call, 0, len(cs))
		for _, c := range cs {
			out = append(out, call{c.Method, c.Path, c.Query, c.Body})
		}
		return out
	}
	objs := make([]obj, 0, len(r.Objects))
	for _, o := range r.Objects {
		objs = append(objs, obj{o.Kind, o.Name, conv(o.Create), conv(o.Delete)})
	}
	sort.SliceStable(objs, func(i, j int) bool {
		if objs[i].Kind != objs[j].Kind {
			return objs[i].Kind < objs[j].Kind
		}
		return objs[i].Name < objs[j].Name
	})
	return yaml.Marshal(map[string]any{"objects": objs})
}
