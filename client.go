package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"

	garage "git.deuxfleurs.fr/garage-sdk/garage-admin-sdk-golang"
)

type GarageClient struct {
	Client *garage.APIClient
	Token  string
	Scheme string
	Host   string
}

func NewGarageClient(scheme, host, token string) (*GarageClient, error) {
	cfg := garage.NewConfiguration()
	cfg.Scheme = scheme
	cfg.Host = host

	client := garage.NewAPIClient(cfg)
	return &GarageClient{
		Client: client,
		Token:  token,
		Scheme: scheme,
		Host:   host,
	}, nil
}

func (c *GarageClient) WithAuth(ctx context.Context) context.Context {
	return context.WithValue(ctx, garage.ContextAccessToken, c.Token)
}

type adminStatusError struct {
	status int
	body   []byte
}

func (e *adminStatusError) Error() string {
	return fmt.Sprintf("API error (status %d): %s", e.status, e.body)
}

// adminJSON decodes only the fields the provider needs when the generated
// SDK would reject additional fields from newer Garage versions.
func (c *GarageClient) adminJSON(ctx context.Context, method, endpoint string, in, out any) error {
	var body io.Reader
	if in != nil {
		data, err := json.Marshal(in)
		if err != nil {
			return fmt.Errorf("failed to marshal request: %w", err)
		}
		body = bytes.NewReader(data)
	}

	url := fmt.Sprintf("%s://%s/v2/%s", c.Scheme, c.Host, endpoint)
	req, err := http.NewRequestWithContext(ctx, method, url, body)
	if err != nil {
		return fmt.Errorf("failed to create request: %w", err)
	}
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("failed to send request: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("failed to read response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return &adminStatusError{status: resp.StatusCode, body: data}
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("failed to unmarshal response: %w", err)
	}
	return nil
}

// garageAPIError adds the response body of an API error to err, because the
// body holds the reason that Garage gives.
func garageAPIError(err error) error {
	var apiErr *garage.GenericOpenAPIError
	if errors.As(err, &apiErr) && len(apiErr.Body()) > 0 {
		return fmt.Errorf("%w: %s", err, apiErr.Body())
	}
	return err
}
