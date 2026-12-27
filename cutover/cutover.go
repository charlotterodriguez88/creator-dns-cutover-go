package cutover

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const stableTTL = 60

type Asset struct {
	Slug       string `json:"slug"`
	Content    string `json:"content"`
	Subscriber string `json:"subscriber"`
}

type Delivery struct {
	Asset       Asset  `json:"asset"`
	Hostname    string `json:"hostname"`
	Target      string `json:"target"`
	TTL         int    `json:"ttl"`
	Subscriber  string `json:"subscriber"`
	Processed   bool   `json:"processed"`
	RollbackDNS string `json:"rollback_dns"`
}

type Decision struct {
	Target      string
	TTL         int
	RollbackDNS string
}

func Decide(target, previous string) Decision {
	return Decision{Target: target, TTL: stableTTL, RollbackDNS: previous}
}

func Process(asset Asset, hostname, previous string) Delivery {
	d := Decide("edge.creator-cdn.example", previous)
	return Delivery{Asset: asset, Hostname: hostname, Target: d.Target, TTL: d.TTL,
		Subscriber: asset.Subscriber, Processed: strings.TrimSpace(asset.Content) != "", RollbackDNS: d.RollbackDNS}
}

type Envelope struct {
	OK       bool            `json:"ok"`
	Data     json.RawMessage `json:"data"`
	Error    json.RawMessage `json:"error"`
	Metadata json.RawMessage `json:"metadata"`
}

type APIError struct {
	Status int
	Detail string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("infrai request rejected (%d): %s", e.Status, e.Detail)
}

type Client struct {
	BaseURL string
	Key     string
	HTTP    *http.Client
}

func (c Client) do(ctx context.Context, method, path string, query map[string]string, body any) (Envelope, error) {
	var payloadBytes []byte
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return Envelope{}, err
		}
		payloadBytes = b
	}
	retries := 0
	for {
		u := strings.TrimRight(c.BaseURL, "/") + path
		if len(query) > 0 {
			values := url.Values{}
			for k, v := range query {
				values.Set(k, v)
			}
			u += "?" + values.Encode()
		}
		req, err := http.NewRequestWithContext(ctx, method, u, bytes.NewReader(payloadBytes))
		if err != nil {
			return Envelope{}, err
		}
		req.Header.Set("Authorization", "Bearer "+c.Key)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Idempotency-Key", "creator-cutover-"+strconv.Itoa(retries))
		res, err := c.HTTP.Do(req)
		if err != nil {
			return Envelope{}, err
		}
		var env Envelope
		decodeErr := json.NewDecoder(res.Body).Decode(&env)
		res.Body.Close()
		if decodeErr != nil {
			return Envelope{}, decodeErr
		}
		if res.StatusCode == http.StatusTooManyRequests && retries < 4 {
			delay := time.Duration(1<<retries) * 100 * time.Millisecond
			if n, parseErr := strconv.Atoi(res.Header.Get("Retry-After")); parseErr == nil && n > 0 {
				delay = time.Duration(n) * time.Second
			}
			timer := time.NewTimer(delay)
			select {
			case <-ctx.Done():
				timer.Stop()
				return Envelope{}, ctx.Err()
			case <-timer.C:
			}
			retries++
			continue
		}
		if !env.OK {
			return env, &APIError{Status: res.StatusCode, Detail: string(env.Error)}
		}
		if res.StatusCode >= 500 {
			return env, fmt.Errorf("transport status %d", res.StatusCode)
		}
		return env, nil
	}
}

func (c Client) AddDomain(ctx context.Context, domain string) (string, error) {
	env, err := c.do(ctx, http.MethodPost, "/v1/dns/domain/add", nil, map[string]string{"domain": domain})
	if err != nil {
		return "", err
	}
	var data struct {
		ZoneID string `json:"zone_id"`
	}
	if err := json.Unmarshal(env.Data, &data); err != nil || data.ZoneID == "" {
		return "", errors.New("domain response did not include zone_id")
	}
	return data.ZoneID, nil
}

func (c Client) UpsertRecord(ctx context.Context, zoneID, name, content string, ttl int) error {
	_, err := c.do(ctx, http.MethodPut, "/v1/dns/record/upsert", nil, map[string]any{
		"zone_id": zoneID, "record_type": "CNAME", "name": name, "content": content, "ttl": ttl,
	})
	return err
}

func (c Client) DeleteRecord(ctx context.Context, zoneID, name string) error {
	_, err := c.do(ctx, http.MethodDelete, "/v1/dns/record/delete", nil, map[string]string{
		"zone_id": zoneID, "record_type": "CNAME", "name": name,
	})
	return err
}

func (c Client) DeleteDomain(ctx context.Context, domain string) error {
	_, err := c.do(ctx, http.MethodDelete, "/v1/dns/domain/delete", nil, map[string]string{"domain": domain})
	return err
}

func (c Client) VerifyDomainDeleted(ctx context.Context, domain string) error {
	_, err := c.do(ctx, http.MethodGet, "/v1/dns/domain/get", map[string]string{"domain": domain}, nil)
	var apiErr *APIError
	if errors.As(err, &apiErr) && apiErr.Status == http.StatusNotFound {
		return nil
	}
	if err == nil {
		return errors.New("domain still exists after cleanup")
	}
	return err
}

func (c Client) Rollback(ctx context.Context, zoneID, name, content string) error {
	return c.UpsertRecord(ctx, zoneID, name, content, stableTTL)
}
