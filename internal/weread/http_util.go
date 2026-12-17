// Copyright 2026 MyDouyin Authors
// SPDX-License-Identifier: Apache-2.0

package weread

import (
	"context"
	"fmt"
	"io"
	"net/http"
)

func newReq(ctx context.Context, u string) (*http.Request, error) {
	return http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
}

func fetchRaw(hc *http.Client, req *http.Request, dst *[]byte) ([]byte, error) {
	resp, err := hc.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, &httpStatusError{Status: resp.StatusCode, Body: string(data[:min(len(data), 200)])}
	}
	if dst != nil {
		*dst = data
	}
	return data, nil
}

var _ = fmt.Sprintf
