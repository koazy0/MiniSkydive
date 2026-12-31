// SPDX-License-Identifier: Apache-2.0
// Port of the optional upstream llm/client.py image cache protocol. See NOTICE.
package model

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	"miniskydive-go/agent"
)

func (c *Client) get(ctx context.Context, url string, auth bool, out any) bool {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return false
	}
	if auth && c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	res, err := c.http.Do(req)
	if err != nil {
		return false
	}
	defer res.Body.Close()
	return res.StatusCode == http.StatusOK && json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(out) == nil
}
func (c *Client) contextLimit(ctx context.Context, other string) int {
	if c.protocol == Responses || c.protocol == Anthropic {
		return 0
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	var response struct {
		Data []struct {
			ID    string `json:"id"`
			Limit int    `json:"max_model_len"`
		} `json:"data"`
	}
	if !c.get(ctx, strings.TrimSuffix(c.endpoint, "/chat/completions")+"/models", true, &response) {
		return 0
	}
	fallback, limit := 0, 0
	for _, item := range response.Data {
		if item.Limit <= 0 {
			continue
		}
		if fallback == 0 {
			fallback = item.Limit
		}
		if (item.ID == c.model || other != "" && item.ID == other) && (limit == 0 || item.Limit < limit) {
			limit = item.Limit
		}
	}
	if limit == 0 {
		return fallback
	}
	return limit
}
func (c *Client) ContextLimit(ctx context.Context) int { return c.contextLimit(ctx, "") }
func (g *Gateway) ContextLimit(ctx context.Context) int {
	c, _ := g.FastModel.(*Client)
	if c == nil {
		return 0
	}
	if r, ok := g.Reflector.(*Client); ok {
		return c.contextLimit(ctx, r.model)
	}
	return c.ContextLimit(ctx)
}
func (c *Client) ImageDedup(ctx context.Context) bool {
	if c.protocol == Responses || c.protocol == Anthropic {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer cancel()
	root := strings.TrimSuffix(strings.TrimSuffix(c.endpoint, "/chat/completions"), "/v1")
	var health struct {
		Enabled bool `json:"image_dedup"`
	}
	return c.get(ctx, root+"/_dedup_health", false, &health) && health.Enabled
}
func (g *Gateway) ImageDedup(ctx context.Context) bool {
	c, ok := g.FastModel.(*Client)
	return ok && c.ImageDedup(ctx)
}

type uploads struct {
	cache *agent.MediaCache
	keys  []string
}

func (u *uploads) image(url string) map[string]string {
	if u == nil || u.cache == nil {
		return map[string]string{"url": url}
	}
	sum := sha256.Sum256([]byte(url))
	key := hex.EncodeToString(sum[:12])
	if u.cache.Known(key) {
		return map[string]string{"url": "cache://" + key}
	}
	u.keys = append(u.keys, key)
	return map[string]string{"url": url, "cache_key": key}
}

var sessionKey = regexp.MustCompile(`^[a-zA-Z0-9_-]{16,128}$`)

func (c *Client) CacheScope() string { return c.endpoint + "#" + c.model }
func (g *Gateway) CacheScope() string {
	if c, ok := g.FastModel.(*Client); ok {
		return c.CacheScope()
	}
	return ""
}
func (g *Gateway) ReleaseMedia(ctx context.Context, key string) {
	if c, ok := g.FastModel.(*Client); ok {
		c.ReleaseMedia(ctx, key)
	}
}

// Best effort as in upstream. Never forward the token to redirects.
func (c *Client) ReleaseMedia(ctx context.Context, key string) {
	if c.protocol == Responses || c.protocol == Anthropic || !sessionKey.MatchString(key) {
		return
	}
	root := strings.TrimSuffix(strings.TrimSuffix(c.endpoint, "/chat/completions"), "/v1")
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, root+"/_dedup_session/"+key, nil)
	if err != nil {
		return
	}
	req.Header.Set("X-SkyDive-Session-Id", key)
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	if res, e := c.http.Do(req); e == nil {
		res.Body.Close()
	}
}
