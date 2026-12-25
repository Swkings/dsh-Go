package social

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"time"
)

const (
	islandStarURL  = "https://api.github.com/user/starred/ccch1mneyyy/dsh-go"
	islandClaimURL = defaultOrigin + "/api/island/claim"
	islandStatsURL = defaultOrigin + "/api/island/stats"
)

var (
	errIslandAuth       = errors.New("social/islandAuth")
	errIslandNotStarred = errors.New("social/islandNotStarred")
	errIslandInvalid    = errors.New("social/islandInvalid")
	errIslandUnsigned   = errors.New("social/islandUnsigned")
	errIslandConsent    = errors.New("social/islandConsent")
)

type claimedIsland struct {
	Island
	AccountID    string `json:"accountId"`
	Login        string `json:"login"`
	ClaimedAt    string `json:"claimedAt"`
	TotalClaimed int64  `json:"totalClaimed"`
	Verified     bool   `json:"verified"`
}

// The mailbox origin is configurable for interoperability tests. OAuth
// requests never use it, and no response can select another issuer.
type islandClient struct {
	transport http.RoundTripper
	issuer    string
}

func (c islandClient) request(ctx context.Context, endpoint, token string, body []byte) (map[string]any, error) {
	method := http.MethodGet
	if endpoint == islandClaimURL {
		method = http.MethodPost
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, errOffline
	}
	req.Header.Set("Accept", "application/json")
	switch endpoint {
	case islandStarURL:
		req.Header.Set("Accept", "application/vnd.github+json")
		req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
		req.Header.Set("Authorization", "Bearer "+token)
	case islandClaimURL:
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+token)
	case islandStatsURL:
	default:
		return nil, errOffline
	}
	client := http.Client{Transport: c.transport, Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		return nil, errOffline
	}
	defer res.Body.Close()
	switch {
	case res.StatusCode == http.StatusTooManyRequests:
		return nil, errLimited
	case res.StatusCode == http.StatusUnauthorized:
		return nil, errIslandAuth
	case endpoint == islandStarURL && res.StatusCode == http.StatusNotFound, endpoint == islandClaimURL && res.StatusCode == http.StatusForbidden:
		return nil, errIslandNotStarred
	case endpoint == islandStarURL:
		if res.StatusCode != http.StatusNoContent {
			return nil, errOffline
		}
		return nil, nil
	case res.StatusCode != http.StatusOK:
		return nil, errOffline
	}
	const limit = 16 << 10
	data, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil || len(data) > limit {
		return nil, errOffline
	}
	result := parseObject(data)
	total, ok := result["totalClaimed"].(int64)
	if result["schemaVersion"] != int64(1) || !ok || total < 0 {
		return nil, errIslandInvalid
	}
	return result, nil
}

func (c islandClient) claim(ctx context.Context, id int64, login, token, fishID string) (*claimedIsland, map[string]any, error) {
	body, _ := json.Marshal(map[string]string{"fishId": fishID})
	result, err := c.request(ctx, islandClaimURL, token, body)
	if err != nil {
		return nil, nil, err
	}
	if result["githubId"] != id || result["handle"] != login || result["fishId"] != fishID {
		return nil, nil, errIslandInvalid
	}
	at, _ := result["claimedAt"].(string)
	total := result["totalClaimed"].(int64)
	if _, err := time.Parse(time.RFC3339Nano, at); err != nil || total < 1 {
		return nil, nil, errIslandInvalid
	}
	_, signed := result["workerSignature"]
	var island *Island
	if signed {
		island = verifyIsland(result, fishID, c.issuer)
	} else {
		island = readIsland(result, fishID)
	}
	if island == nil {
		return nil, nil, errIslandInvalid
	}
	claim := &claimedIsland{Island: *island, AccountID: strconv.FormatInt(id, 10), Login: login, ClaimedAt: at, TotalClaimed: total, Verified: signed}
	if !signed {
		return claim, nil, nil
	}
	// Only SocialCardCodec's public proof fields belong on a signed card.
	// Claimed-at time, global counts, and additional server data stay off it.
	proof := map[string]any{
		"serialNo": island.SerialNo, "githubId": id, "handle": login, "fishId": fishID,
		"dna": island.DNA, "dnaHash": result["dnaHash"], "workerSignature": result["workerSignature"],
	}
	return claim, proof, nil
}
