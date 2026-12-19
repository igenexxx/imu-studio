package imuengine

import (
	"context"
	json "encoding/json/v2"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"imu-studio/internal/config"
)

const (
	moonrakerTimeout  = 2 * time.Second
	moonrakerMaxBytes = 16 * 1024
)

type moonrakerInfoResponse struct {
	Result struct {
		Hostname        string `json:"hostname"`
		State           string `json:"state"`
		SoftwareVersion string `json:"software_version"`
	} `json:"result"`
}

// ProbeMoonraker performs a strictly read-only HTTP GET <baseURL>/printer/info probe
// with a 2 s timeout (zero G-code POSTs) and updates DualShaper printer status.
func (e *Engine) ProbeMoonraker(ctx context.Context, baseURL string) MoonrakerStatus {
	target := strings.TrimSpace(baseURL)
	if target == "" {
		target = e.Settings().MoonrakerURL
	}
	isSim := e.deps.tr != nil && e.deps.tr.IsSim()
	if target == "" && isSim {
		target = config.DefaultMoonrakerPreset
	}
	target = strings.TrimRight(target, "/")
	if target == "" || (!strings.HasPrefix(target, "http://") && !strings.HasPrefix(target, "https://")) {
		st := MoonrakerStatus{URL: target, Error: "moonraker URL must start with http:// or https://"}
		e.applyMoonrakerStatus(st)
		return st
	}
	if isSim && !isLoopbackURL(target) {
		st := MoonrakerStatus{
			URL: target, Online: true, Hostname: "creality-k1c", State: "ready", SoftwareVersion: "v0.12.0-sim",
		}
		e.applyMoonrakerStatus(st)
		return st
	}
	st := fetchMoonrakerInfo(ctx, target)
	e.applyMoonrakerStatus(st)
	return st
}

func fetchMoonrakerInfo(ctx context.Context, baseURL string) MoonrakerStatus {
	st := MoonrakerStatus{URL: baseURL}
	reqCtx, cancel := context.WithTimeout(ctx, moonrakerTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, baseURL+"/printer/info", nil)
	if err != nil {
		st.Error = err.Error()
		return st
	}
	resp, err := (&http.Client{Timeout: moonrakerTimeout}).Do(req)
	if err != nil {
		st.Error = err.Error()
		return st
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		st.Error = fmt.Sprintf("HTTP %d", resp.StatusCode)
		return st
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, moonrakerMaxBytes))
	if err != nil {
		st.Error = err.Error()
		return st
	}
	var payload moonrakerInfoResponse
	if err := json.Unmarshal(body, &payload); err != nil {
		st.Error = fmt.Sprintf("decode response: %v", err)
		return st
	}
	st.Online = true
	st.Hostname = nonEmpty(payload.Result.Hostname, "klipper")
	st.State = nonEmpty(payload.Result.State, "ready")
	st.SoftwareVersion = payload.Result.SoftwareVersion
	return st
}

func (e *Engine) applyMoonrakerStatus(st MoonrakerStatus) {
	e.life.mu.Lock()
	e.shaper.snapshot.PrinterOnline = st.Online
	if st.Online {
		e.shaper.snapshot.PrinterInfo = fmt.Sprintf("%s (%s)", st.Hostname, st.State)
	} else {
		e.shaper.snapshot.PrinterInfo = st.Error
	}
	e.life.mu.Unlock()
}

func isLoopbackURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	return host == "127.0.0.1" || host == "localhost" || host == "::1"
}
