package fetch

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/NandishwarSingh/nexus/hub/internal/safehttp"
)

// Some sites turn programs away, and Apify has readers for them that are paid by the row.
var apifyAPI = "https://api.apify.com/v2"

// apify runs one of its readers and gives back the rows. The run ends by itself at most dollars, whatever it was asked for.
func (f *Fetcher) apify(ctx context.Context, actor string, input any, most float64, rows any) error {
	b, err := os.ReadFile(f.Apify)
	key := strings.TrimSpace(string(b))
	if err != nil || key == "" {
		return errors.New("the file with the Apify key can't be read")
	}
	call := func(method, path string, body []byte, v any) error {
		req, err := http.NewRequestWithContext(ctx, method, apifyAPI+path, bytes.NewReader(body))
		if err != nil {
			return err
		}
		b, _, err := safehttp.Do(req, 16<<20, map[string]string{"Authorization": "Bearer " + key, "Content-Type": "application/json"})
		if err != nil {
			var code safehttp.StatusError
			if errors.As(err, &code) {
				switch int(code) {
				case http.StatusUnauthorized:
					return errors.New("Apify doesn't know this key")
				case http.StatusPaymentRequired, http.StatusForbidden:
					return errors.New("Apify won't run it, this month's allowance may be used up")
				}
			}
			return fmt.Errorf("Apify: %w", err)
		}
		return json.Unmarshal(b, v)
	}
	in, err := json.Marshal(input)
	if err != nil {
		return err
	}
	var run struct {
		Data struct {
			ID, Status string
			Rows       string `json:"defaultDatasetId"`
		}
	}
	if err := call(http.MethodPost, fmt.Sprintf("/acts/%s/runs?timeout=100&maxTotalChargeUsd=%g", strings.Replace(actor, "/", "~", 1), most), in, &run); err != nil {
		return err
	}
	for run.Data.Status == "READY" || run.Data.Status == "RUNNING" {
		if err := call(http.MethodGet, "/actor-runs/"+url.PathEscape(run.Data.ID)+"?waitForFinish=20", nil, &run); err != nil {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(gap / 2):
		}
	}
	if run.Data.Status != "SUCCEEDED" {
		return fmt.Errorf("the reader on Apify stopped: %s", strings.ToLower(run.Data.Status))
	}
	return call(http.MethodGet, "/datasets/"+url.PathEscape(run.Data.Rows)+"/items?clean=true", nil, rows)
}
