package main

import (
	"crypto/tls"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

const (
	defaultTargetURL = "https://httpbin.org/ip"
	envProxyURL      = "SOCKS_PROXY_URL"
	envProxyURLAlias = "PROXY_URL"
	envTargetURL     = "TARGET_URL"
)

var proxyURLEnvVars = []string{envProxyURL, envProxyURLAlias}

type proxyConfig struct {
	transportURL   *url.URL
	displayURL     string
	originalScheme string
	host           string
	port           string
	hasUserInfo    bool
}

func main() {
	log.SetOutput(os.Stderr)
	log.SetFlags(log.LstdFlags | log.Lmicroseconds)
	log.SetPrefix("[go-socks5] ")

	defaultProxyURL, defaultProxyEnv := proxyURLFromEnv()
	proxyFlag := flag.String("proxy", defaultProxyURL, fmt.Sprintf("SOCKS proxy URL (scheme, optional userinfo, host, and port), e.g. socks5h://user:pass@host:port. Defaults to first set of %s.", strings.Join(proxyURLEnvVars, ", ")))
	targetFlag := flag.String("url", envOrDefault(envTargetURL, defaultTargetURL), fmt.Sprintf("URL to request through the proxy. Defaults to %s or %s.", envTargetURL, defaultTargetURL))
	timeoutFlag := flag.Duration("timeout", 30*time.Second, "overall request timeout")
	maxBodyBytesFlag := flag.Int64("max-body-bytes", 16*1024, "maximum response payload bytes to write to stdout")
	flag.Parse()

	proxySource := "none"
	if defaultProxyEnv != "" {
		proxySource = "$" + defaultProxyEnv
	}
	if flagWasSet("proxy") {
		proxySource = "-proxy flag"
	}

	targetSource := "default"
	if strings.TrimSpace(os.Getenv(envTargetURL)) != "" {
		targetSource = "$" + envTargetURL
	}
	if flagWasSet("url") {
		targetSource = "-url flag"
	}

	log.Printf("step=startup proxy_source=%q target_source=%q timeout=%s max_body_bytes=%d", proxySource, targetSource, *timeoutFlag, *maxBodyBytesFlag)

	proxy, err := parseProxyURL(*proxyFlag)
	if err != nil {
		log.Fatalf("step=parse_proxy error=%v", err)
	}

	targetURL, err := parseTargetURL(*targetFlag)
	if err != nil {
		log.Fatalf("step=parse_target error=%v", err)
	}

	log.Printf("step=target_parsed url=%s scheme=%q host=%q", targetURL.Redacted(), targetURL.Scheme, targetURL.Host)
	log.Printf("step=proxy_parsed url=%s host=%q port=%q original_scheme=%q transport_scheme=%q auth_configured=%t", proxy.displayURL, proxy.host, proxy.port, proxy.originalScheme, proxy.transportURL.Scheme, proxy.hasUserInfo)
	if proxy.originalScheme == "socks5h" {
		log.Printf("step=proxy_scheme_normalized note=%q", "socks5h input is passed to net/http.Transport as socks5; Go sends the target hostname to the SOCKS proxy for remote DNS behavior")
	}

	transport := &http.Transport{
		Proxy:               http.ProxyURL(proxy.transportURL),
		TLSHandshakeTimeout: 10 * time.Second,
	}
	defer transport.CloseIdleConnections()

	client := &http.Client{
		Timeout:   *timeoutFlag,
		Transport: transport,
	}

	req, err := http.NewRequest(http.MethodGet, targetURL.String(), nil)
	if err != nil {
		log.Fatalf("step=create_request error=%v", err)
	}
	req.Header.Set("User-Agent", "go-socks5/0.1")

	log.Printf("step=request_ready method=%s url=%s user_agent=%q", req.Method, targetURL.Redacted(), req.Header.Get("User-Agent"))

	start := time.Now()
	req = withLoggingTrace(req, start)

	log.Printf("step=request_start target=%s proxy=%s", targetURL.Redacted(), proxy.displayURL)
	resp, err := client.Do(req)
	if err != nil {
		log.Fatalf("step=request_failed elapsed=%s error=%v", elapsed(start), err)
	}
	defer resp.Body.Close()

	log.Printf("step=response_received status=%q status_code=%d proto=%s elapsed=%s content_length=%d content_type=%q", resp.Status, resp.StatusCode, resp.Proto, elapsed(start), resp.ContentLength, resp.Header.Get("Content-Type"))
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		log.Printf("step=response_non_2xx status_code=%d note=%q", resp.StatusCode, "payload is still written to stdout")
	}

	body, truncated, err := readBodySnippet(resp.Body, *maxBodyBytesFlag)
	if err != nil {
		log.Fatalf("step=read_response_body error=%v", err)
	}

	log.Printf("step=response_body_read bytes=%d truncated=%t", len(body), truncated)
	if truncated {
		log.Printf("step=response_body_truncated max_body_bytes=%d hint=%q", *maxBodyBytesFlag, "increase -max-body-bytes to return more payload bytes")
	}

	log.Printf("step=payload_write destination=stdout bytes=%d", len(body))
	if _, err := io.WriteString(os.Stdout, body); err != nil {
		log.Fatalf("step=write_payload error=%v", err)
	}

	log.Printf("step=done total_elapsed=%s", elapsed(start))
}

func proxyURLFromEnv() (value string, envName string) {
	for _, name := range proxyURLEnvVars {
		value := strings.TrimSpace(os.Getenv(name))
		if value != "" {
			return value, name
		}
	}
	return "", ""
}

func envOrDefault(envName string, fallback string) string {
	value := strings.TrimSpace(os.Getenv(envName))
	if value == "" {
		return fallback
	}
	return value
}

func flagWasSet(name string) bool {
	wasSet := false
	flag.Visit(func(f *flag.Flag) {
		if f.Name == name {
			wasSet = true
		}
	})
	return wasSet
}

func parseProxyURL(raw string) (*proxyConfig, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, fmt.Errorf("missing proxy URL; pass -proxy or set one of %s", strings.Join(proxyURLEnvVars, ", "))
	}

	parsed, err := url.Parse(raw)
	if err != nil {
		return nil, errors.New("must be a valid proxy URL")
	}

	originalScheme := strings.ToLower(parsed.Scheme)
	if originalScheme != "socks5h" && originalScheme != "socks5" {
		return nil, fmt.Errorf("unsupported proxy scheme %q; use socks5h:// or socks5://", parsed.Scheme)
	}
	if parsed.Host == "" || parsed.Hostname() == "" {
		return nil, errors.New("proxy URL must include a host")
	}
	if parsed.Path != "" || parsed.RawQuery != "" || parsed.Fragment != "" {
		return nil, errors.New("proxy URL must not include path, query, or fragment")
	}
	if err := validatePort(parsed.Port()); err != nil {
		return nil, err
	}

	transportURL := *parsed
	// net/http.Transport documents support for socks5://, not socks5h://.
	// For HTTP(S) requests, Go's SOCKS5 implementation sends the target hostname
	// to the SOCKS proxy, so normalizing socks5h -> socks5 preserves the remote-DNS
	// behavior we want to exercise.
	transportURL.Scheme = "socks5"

	displayHost := net.JoinHostPort(parsed.Hostname(), parsed.Port())
	displayURL := fmt.Sprintf("%s://%s", originalScheme, displayHost)
	return &proxyConfig{
		transportURL:   &transportURL,
		displayURL:     displayURL,
		originalScheme: originalScheme,
		host:           parsed.Hostname(),
		port:           parsed.Port(),
		hasUserInfo:    parsed.User != nil && parsed.User.String() != "",
	}, nil
}

func validatePort(port string) error {
	if port == "" {
		return errors.New("proxy URL must include an explicit port")
	}
	n, err := strconv.Atoi(port)
	if err != nil || n < 1 || n > 65535 {
		return fmt.Errorf("proxy URL port %q is invalid", port)
	}
	return nil
}

func parseTargetURL(raw string) (*url.URL, error) {
	parsed, err := url.ParseRequestURI(strings.TrimSpace(raw))
	if err != nil {
		return nil, err
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return nil, fmt.Errorf("unsupported target scheme %q; use http:// or https://", parsed.Scheme)
	}
	if parsed.Host == "" {
		return nil, errors.New("target URL must include a host")
	}
	return parsed, nil
}

func withLoggingTrace(req *http.Request, start time.Time) *http.Request {
	trace := &httptrace.ClientTrace{
		GetConn: func(hostPort string) {
			log.Printf("trace=get_conn host_port=%q elapsed=%s", hostPort, elapsed(start))
		},
		GotConn: func(info httptrace.GotConnInfo) {
			log.Printf("trace=got_conn reused=%t was_idle=%t idle_time=%s local_addr=%q remote_addr=%q elapsed=%s", info.Reused, info.WasIdle, info.IdleTime.Round(time.Millisecond), addrString(info.Conn.LocalAddr()), addrString(info.Conn.RemoteAddr()), elapsed(start))
		},
		DNSStart: func(info httptrace.DNSStartInfo) {
			log.Printf("trace=dns_start host=%q elapsed=%s", info.Host, elapsed(start))
		},
		DNSDone: func(info httptrace.DNSDoneInfo) {
			addrs := make([]string, 0, len(info.Addrs))
			for _, addr := range info.Addrs {
				addrs = append(addrs, addr.String())
			}
			log.Printf("trace=dns_done addrs=%q coalesced=%t error=%v elapsed=%s", strings.Join(addrs, ","), info.Coalesced, info.Err, elapsed(start))
		},
		ConnectStart: func(network, addr string) {
			log.Printf("trace=connect_start network=%q addr=%q elapsed=%s", network, addr, elapsed(start))
		},
		ConnectDone: func(network, addr string, err error) {
			log.Printf("trace=connect_done network=%q addr=%q error=%v elapsed=%s", network, addr, err, elapsed(start))
		},
		TLSHandshakeStart: func() {
			log.Printf("trace=tls_handshake_start elapsed=%s", elapsed(start))
		},
		TLSHandshakeDone: func(_ tls.ConnectionState, err error) {
			log.Printf("trace=tls_handshake_done error=%v elapsed=%s", err, elapsed(start))
		},
		WroteHeaders: func() {
			log.Printf("trace=wrote_headers elapsed=%s", elapsed(start))
		},
		WroteRequest: func(info httptrace.WroteRequestInfo) {
			log.Printf("trace=wrote_request error=%v elapsed=%s", info.Err, elapsed(start))
		},
		GotFirstResponseByte: func() {
			log.Printf("trace=got_first_response_byte elapsed=%s", elapsed(start))
		},
	}
	return req.WithContext(httptrace.WithClientTrace(req.Context(), trace))
}

func addrString(addr net.Addr) string {
	if addr == nil {
		return ""
	}
	return addr.String()
}

func elapsed(start time.Time) time.Duration {
	return time.Since(start).Round(time.Millisecond)
}

func readBodySnippet(r io.Reader, maxBytes int64) (string, bool, error) {
	if maxBytes < 0 {
		maxBytes = 0
	}
	data, err := io.ReadAll(io.LimitReader(r, maxBytes+1))
	if err != nil {
		return "", false, err
	}
	truncated := int64(len(data)) > maxBytes
	if truncated {
		data = data[:maxBytes]
	}
	return string(data), truncated, nil
}
