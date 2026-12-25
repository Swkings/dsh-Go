package desktop

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"runtime"
	"time"
	"unicode/utf8"

	"github.com/wailsapp/wails/v3/pkg/application"
)

var communitySources = map[string]string{
	"github":   "https://raw.githubusercontent.com/ccch1mneyyy/dsh-go/main/community.json",
	"jsdelivr": "https://cdn.jsdelivr.net/gh/ccch1mneyyy/dsh-go@main/community.json",
	"fastly":   "https://fastly.jsdelivr.net/gh/ccch1mneyyy/dsh-go@main/community.json",
}

// A feed request never follows a caller-supplied address or a redirect.
func (s *Service) CommunityFeed(ctx context.Context, source string) (string, error) {
	return readCommunityFeed(ctx, source, nil)
}

func readCommunityFeed(ctx context.Context, source string, transport http.RoundTripper) (string, error) {
	address, ok := communitySources[source]
	if !ok {
		return "", errors.New("community/source")
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return "", errors.New("community/source")
	}
	request.Header.Set("Accept", "application/json")
	client := http.Client{
		Timeout: 15 * time.Second, Transport: transport,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	response, err := client.Do(request)
	if err != nil {
		return "", errors.New("community/network")
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return "", errors.New("community/network")
	}
	const limit = 256 * 1024
	raw, err := io.ReadAll(io.LimitReader(response.Body, limit+1))
	if err != nil || len(raw) > limit || !utf8.Valid(raw) {
		return "", errors.New("community/invalid-feed")
	}
	return string(raw), nil
}

func communityLink(link string) (string, error) {
	safe, err := application.ValidateAndSanitizeURL(link)
	if err != nil {
		return "", errors.New("community/invalid-link")
	}
	u, err := url.Parse(safe)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil {
		return "", errors.New("community/invalid-link")
	}
	return safe, nil
}

func (s *Service) OpenCommunityLink(link string) error {
	safe, err := communityLink(link)
	if err != nil {
		return err
	}
	if runtime.GOOS == "android" || runtime.GOOS == "ios" {
		application.Mobile.OpenURL(safe)
	} else if err := application.Get().Browser.OpenURL(safe); err != nil {
		return errors.New("community/open")
	}
	return nil
}
