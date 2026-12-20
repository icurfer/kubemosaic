// file_path: apiserver/common/authn_test.go
//
// Aggregated API 인증 미들웨어의 인증서 검증과 차단 동작을 확인한다.
package common

import (
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"net/http"
	"net/http/httptest"
	"testing"
)

func certWithCN(cn string) *x509.Certificate {
	return &x509.Certificate{Subject: pkix.Name{CommonName: cn}}
}

// verifiedChains 로 "검증 성공한 peer 인증서"를 흉내낸다.
func reqWithVerifiedCN(cn string) *http.Request {
	r := httptest.NewRequest(http.MethodGet, "/apis/aggregation.kubemosaic.example.com/v1/usernamespaces", nil)
	r.TLS = &tls.ConnectionState{
		VerifiedChains: [][]*x509.Certificate{{certWithCN(cn)}},
	}
	return r
}

func reqNoCert() *http.Request {
	r := httptest.NewRequest(http.MethodGet, "/apis/aggregation.kubemosaic.example.com/v1/usernamespaces", nil)
	r.TLS = &tls.ConnectionState{} // handshake 는 됐지만 클라이언트 인증서 없음
	return r
}

func newCfg(names ...string) *ProxyAuthConfig {
	m := map[string]struct{}{}
	for _, n := range names {
		m[n] = struct{}{}
	}
	return &ProxyAuthConfig{CAPool: x509.NewCertPool(), AllowedNames: m}
}

func runMW(cfg *ProxyAuthConfig, r *http.Request) int {
	passed := false
	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		passed = true
		w.WriteHeader(http.StatusOK)
	})
	rec := httptest.NewRecorder()
	RequireProxyClient(next, cfg).ServeHTTP(rec, r)
	if passed && rec.Code != http.StatusOK {
		return -1
	}
	return rec.Code
}

func TestRequireProxyClient(t *testing.T) {
	cases := []struct {
		desc string
		cfg  *ProxyAuthConfig
		req  *http.Request
		want int
	}{
		{"허용 CN → 통과", newCfg("front-proxy-client"), reqWithVerifiedCN("front-proxy-client"), http.StatusOK},
		{"위조: 검증된 인증서 없음 → 401", newCfg("front-proxy-client"), reqNoCert(), http.StatusUnauthorized},
		{"CN 불일치 → 401", newCfg("front-proxy-client"), reqWithVerifiedCN("attacker"), http.StatusUnauthorized},
		{"허용 목록 비어있음 → 전부 401", newCfg(), reqWithVerifiedCN("front-proxy-client"), http.StatusUnauthorized},
		{"cfg nil (CA 로드 실패) → 503 fail-closed", nil, reqWithVerifiedCN("front-proxy-client"), http.StatusServiceUnavailable},
	}
	for _, c := range cases {
		if got := runMW(c.cfg, c.req); got != c.want {
			t.Errorf("%s: status=%d, want %d", c.desc, got, c.want)
		}
	}
}

func TestParseAllowedNames(t *testing.T) {
	cases := []struct {
		raw  string
		want int
	}{
		{`["front-proxy-client"]`, 1},
		{`["a","b"]`, 2},
		{``, 0},
		{`not-json`, 0},
		{`[]`, 0},
	}
	for _, c := range cases {
		if got := len(parseAllowedNames(c.raw)); got != c.want {
			t.Errorf("parseAllowedNames(%q) = %d개, want %d", c.raw, got, c.want)
		}
	}
}
