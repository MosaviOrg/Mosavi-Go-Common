package switchboard

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/google/uuid"
)

// resolveInstanceID detects the ID automatically in the following order when cfg.InstanceID is left empty:
//  1. ECS_CONTAINER_METADATA_URI_V4 → the last segment of the TaskARN from the task metadata
//  2. the HOSTNAME environment variable
//  3. a random UUID (fallback)
func resolveInstanceID(explicit string) string {
	if explicit != "" {
		return explicit
	}
	if metaURI := os.Getenv("ECS_CONTAINER_METADATA_URI_V4"); metaURI != "" {
		if taskArn, err := fetchECSTaskARN(metaURI + "/task"); err == nil && taskArn != "" {
			if idx := strings.LastIndex(taskArn, "/"); idx >= 0 && idx+1 < len(taskArn) {
				return taskArn[idx+1:]
			}
			return taskArn
		}
	}
	if hn := strings.TrimSpace(os.Getenv("HOSTNAME")); hn != "" {
		return hn
	}
	return uuid.NewString()
}

type ecsTaskMeta struct {
	TaskARN string `json:"TaskARN"`
}

// fetchECSTaskARN calls the ECS task metadata endpoint to get the ARN of this task.
// The timeout is short by design - when the endpoint is unavailable it gives up quickly and lets the fallback use HOSTNAME / UUID.
func fetchECSTaskARN(url string) (string, error) {
	client := &http.Client{
		Timeout: 1200 * time.Millisecond,
		Transport: &http.Transport{
			DialContext: (&net.Dialer{
				Timeout:   800 * time.Millisecond,
				KeepAlive: 30 * time.Second,
			}).DialContext,
			TLSHandshakeTimeout:   800 * time.Millisecond,
			ResponseHeaderTimeout: 800 * time.Millisecond,
		},
	}
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("status %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if err != nil {
		return "", err
	}
	var meta ecsTaskMeta
	if err := json.Unmarshal(body, &meta); err != nil {
		return "", err
	}
	return strings.TrimSpace(meta.TaskARN), nil
}
