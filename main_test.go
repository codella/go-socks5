package main

import "testing"

func TestParseProxyURL(t *testing.T) {
	tests := []struct {
		name            string
		raw             string
		wantScheme      string
		wantDisplay     string
		wantTransport   string
		wantUser        string
		wantPassword    string
		wantHasUserInfo bool
		wantErrContains string
	}{
		{
			name:            "socks5h normalizes to socks5 transport",
			raw:             "socks5h://user:pa%3Ass%40word@proxy.example.com:1080",
			wantScheme:      "socks5h",
			wantDisplay:     "socks5h://proxy.example.com:1080",
			wantTransport:   "socks5",
			wantUser:        "user",
			wantPassword:    "pa:ss@word",
			wantHasUserInfo: true,
		},
		{
			name:          "socks5 is accepted",
			raw:           "socks5://proxy.example.com:1080",
			wantScheme:    "socks5",
			wantDisplay:   "socks5://proxy.example.com:1080",
			wantTransport: "socks5",
		},
		{
			name:            "http rejected",
			raw:             "http://proxy.example.com:1080",
			wantErrContains: "unsupported proxy scheme",
		},
		{
			name:            "missing port rejected",
			raw:             "socks5h://proxy.example.com",
			wantErrContains: "explicit port",
		},
		{
			name:            "path rejected",
			raw:             "socks5h://proxy.example.com:1080/path",
			wantErrContains: "must not include path",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg, err := parseProxyURL(tt.raw)
			if tt.wantErrContains != "" {
				if err == nil {
					t.Fatalf("expected error containing %q", tt.wantErrContains)
				}
				if !contains(err.Error(), tt.wantErrContains) {
					t.Fatalf("expected error containing %q, got %q", tt.wantErrContains, err.Error())
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if cfg.originalScheme != tt.wantScheme {
				t.Fatalf("original scheme: want %q, got %q", tt.wantScheme, cfg.originalScheme)
			}
			if cfg.displayURL != tt.wantDisplay {
				t.Fatalf("display URL: want %q, got %q", tt.wantDisplay, cfg.displayURL)
			}
			if cfg.transportURL.Scheme != tt.wantTransport {
				t.Fatalf("transport scheme: want %q, got %q", tt.wantTransport, cfg.transportURL.Scheme)
			}
			if cfg.hasUserInfo != tt.wantHasUserInfo {
				t.Fatalf("has userinfo: want %t, got %t", tt.wantHasUserInfo, cfg.hasUserInfo)
			}
			if tt.wantUser != "" {
				gotPassword, _ := cfg.transportURL.User.Password()
				if cfg.transportURL.User.Username() != tt.wantUser || gotPassword != tt.wantPassword {
					t.Fatalf("userinfo: want %q:%q, got %q:%q", tt.wantUser, tt.wantPassword, cfg.transportURL.User.Username(), gotPassword)
				}
			}
		})
	}
}

func TestParseTargetURL(t *testing.T) {
	if _, err := parseTargetURL("https://httpbin.org/ip"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if _, err := parseTargetURL("ftp://example.com"); err == nil {
		t.Fatal("expected unsupported scheme error")
	}
}

func TestProxyURLFromEnv(t *testing.T) {
	t.Setenv(envProxyURL, "socks5h://user:pass@proxy.example.com:1080")
	t.Setenv(envProxyURLAlias, "socks5h://alias.example.com:1080")

	value, envName := proxyURLFromEnv()
	if envName != envProxyURL {
		t.Fatalf("env name: want %q, got %q", envProxyURL, envName)
	}
	if value != "socks5h://user:pass@proxy.example.com:1080" {
		t.Fatalf("env value: got %q", value)
	}
}

func TestProxyURLFromEnvAlias(t *testing.T) {
	t.Setenv(envProxyURL, "")
	t.Setenv(envProxyURLAlias, "socks5://proxy.example.com:1080")

	value, envName := proxyURLFromEnv()
	if envName != envProxyURLAlias {
		t.Fatalf("env name: want %q, got %q", envProxyURLAlias, envName)
	}
	if value != "socks5://proxy.example.com:1080" {
		t.Fatalf("env value: got %q", value)
	}
}

func contains(s, substr string) bool {
	for i := 0; i+len(substr) <= len(s); i++ {
		if s[i:i+len(substr)] == substr {
			return true
		}
	}
	return false
}
