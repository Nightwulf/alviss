package transport

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

// redirectServer redirects /a to /b to /c, which echoes the method, the
// body and the header Authorization; /loop redirects to itself and /cross
// redirects to the URL in the query parameter to.
func redirectServer(t *testing.T) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		switch request.URL.Path {
		case "/a":
			http.Redirect(writer, request, "/b", http.StatusFound)
		case "/b":
			http.Redirect(writer, request, "/c", http.StatusMovedPermanently)
		case "/303":
			http.Redirect(writer, request, "/c", http.StatusSeeOther)
		case "/307":
			http.Redirect(writer, request, "/c", http.StatusTemporaryRedirect)
		case "/loop":
			http.Redirect(writer, request, "/loop", http.StatusFound)
		case "/cross":
			http.Redirect(writer, request, request.URL.Query().Get("to"), http.StatusFound)
		case "/nowhere":
			writer.WriteHeader(http.StatusFound)
		default:
			body, _ := io.ReadAll(request.Body)
			io.WriteString(writer, request.Method+" "+string(body)+" "+request.Header.Get("Authorization")+" "+request.Header.Get("Content-Type"))
		}
	}))
	t.Cleanup(server.Close)
	return server
}

func TestRedirects(t *testing.T) {
	server := redirectServer(t)
	client := NewClient(testVersion)
	follow := Options{FollowRedirects: true, MaxRedirects: 10}

	t.Run("HTTP-011/MET-006/redirects are followed and every hop is recorded with its metrics", func(t *testing.T) {
		response := mustDo(t, client, Request{Method: "GET", URL: server.URL + "/a", Options: follow})
		if string(response.Body) != "GET   " || len(response.Hops) != 2 {
			t.Fatalf("body %q, hops %+v", response.Body, response.Hops)
		}
		for idx, want := range []struct {
			path   string
			status int
		}{{"/a", http.StatusFound}, {"/b", http.StatusMovedPermanently}} {
			hop := response.Hops[idx]
			if hop.URL != server.URL+want.path || hop.StatusCode != want.status || hop.Reason == "" || hop.Metrics.Total <= 0 ||
				!strings.HasPrefix(string(hop.Metrics.EffectiveRequest), "GET "+want.path+" ") {
				t.Errorf("hop %d = %+v", idx, hop)
			}
		}
	})

	t.Run("HTTP-011/without following, the redirect itself is the response", func(t *testing.T) {
		response := mustDo(t, client, Request{Method: "GET", URL: server.URL + "/a"})
		if response.StatusCode != http.StatusFound || len(response.Hops) != 0 {
			t.Errorf("status %d, hops %d", response.StatusCode, len(response.Hops))
		}
	})

	t.Run("HTTP-011/at most the configured number of redirects is followed", func(t *testing.T) {
		response := mustDo(t, client, Request{Method: "GET", URL: server.URL + "/loop", Options: Options{FollowRedirects: true, MaxRedirects: 3}})
		if response.StatusCode != http.StatusFound || len(response.Hops) != 3 {
			t.Errorf("status %d, hops %d", response.StatusCode, len(response.Hops))
		}
	})

	t.Run("HTTP-011/303 and 302 after POST continue with GET without body, 307 repeats the request", func(t *testing.T) {
		headers := []Header{{Name: "Content-Type", Value: "text/plain"}, {Name: "Host", Value: strings.TrimPrefix(server.URL, "http://")}}
		cases := map[string]string{
			"/303": "GET   ",
			"/a":   "GET   ",
			"/307": "POST data  text/plain",
		}
		for path, want := range cases {
			response := mustDo(t, client, Request{Method: "POST", URL: server.URL + path, Body: []byte("data"), Headers: headers, Options: follow})
			if string(response.Body) != want {
				t.Errorf("%s: %q, want %q", path, response.Body, want)
			}
		}
		if response := mustDo(t, client, Request{Method: "HEAD", URL: server.URL + "/303", Options: follow}); response.StatusCode != http.StatusOK {
			t.Errorf("HEAD after 303: %d", response.StatusCode)
		}
	})

	t.Run("HTTP-011/credentials are sent to the same host only", func(t *testing.T) {
		other := redirectServer(t)
		authorization := []Header{{Name: "Authorization", Value: "Bearer secret"}}
		same := mustDo(t, client, Request{Method: "GET", URL: server.URL + "/cross?to=" + url.QueryEscape(server.URL+"/c"), Headers: authorization, Options: follow})
		cross := mustDo(t, client, Request{Method: "GET", URL: server.URL + "/cross?to=" + url.QueryEscape(other.URL+"/c"), Headers: authorization, Options: follow})
		if string(same.Body) != "GET  Bearer secret " || string(cross.Body) != "GET   " {
			t.Errorf("same host %q, other host %q", same.Body, cross.Body)
		}
	})

	t.Run("HTTP-011/a redirect without valid location is the response", func(t *testing.T) {
		if response := mustDo(t, client, Request{Method: "GET", URL: server.URL + "/nowhere", Options: follow}); response.StatusCode != http.StatusFound {
			t.Errorf("status %d", response.StatusCode)
		}
		if _, ok := redirect(Request{URL: server.URL}, http.StatusFound, "http://[::1"); ok {
			t.Error("an invalid location is followed")
		}
		if _, ok := redirect(Request{URL: "::"}, http.StatusFound, "/x"); ok {
			t.Error("a redirect from an invalid URL is followed")
		}
	})
}

func TestCookies(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.URL.Path == "/login" {
			http.SetCookie(writer, &http.Cookie{Name: "session", Value: "s1", Path: "/"})
			http.Redirect(writer, request, "/me", http.StatusFound)
			return
		}
		cookie, _ := request.Cookie("session")
		if cookie != nil {
			io.WriteString(writer, cookie.Value)
		}
	}))
	defer server.Close()
	client := NewClient(testVersion)

	t.Run("HTTP-016/cookies are stored in the jar and sent with later requests, also after a redirect", func(t *testing.T) {
		jar, _ := cookiejar.New(nil)
		options := Options{Jar: jar, FollowRedirects: true, MaxRedirects: 5}
		if response := mustDo(t, client, Request{Method: "GET", URL: server.URL + "/login", Options: options}); string(response.Body) != "s1" {
			t.Errorf("after the redirect: %q", response.Body)
		}
		if response := mustDo(t, client, Request{Method: "GET", URL: server.URL + "/me", Options: options}); string(response.Body) != "s1" {
			t.Errorf("later request: %q", response.Body)
		}
	})

	t.Run("HTTP-017/without jar no cookies are stored or sent", func(t *testing.T) {
		if response := mustDo(t, client, Request{Method: "GET", URL: server.URL + "/login", Options: Options{FollowRedirects: true, MaxRedirects: 5}}); string(response.Body) != "" {
			t.Errorf("cookie sent: %q", response.Body)
		}
	})
}

func TestProxy(t *testing.T) {
	t.Run("HTTP-015/the configured proxy receives the request", func(t *testing.T) {
		proxy := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
			io.WriteString(writer, "via proxy "+request.URL.String())
		}))
		defer proxy.Close()
		client := NewClient(testVersion)
		for _, address := range []string{proxy.URL, strings.TrimPrefix(proxy.URL, "http://")} {
			response := mustDo(t, client, Request{Method: "GET", URL: "http://api.example.invalid/x", Options: Options{Proxy: address}})
			if string(response.Body) != "via proxy http://api.example.invalid/x" {
				t.Errorf("%s: %q", address, response.Body)
			}
		}
		if _, err := client.Do(t.Context(), Request{Method: "GET", URL: "http://api.example.invalid/", Options: Options{Proxy: "http://"}}); err == nil {
			t.Error("an invalid proxy URL was accepted")
		}
	})

	t.Run("HTTP-015/without configured proxy the environment variables apply", func(t *testing.T) {
		environment := map[string]string{"HTTP_PROXY": "proxy.example:3128", "https_proxy": "http://secure.example:8443",
			"NO_PROXY": "internal.example, .corp.example,10.0.0.0/8,192.168.1.4, shop.example:8080"}
		proxy := environmentProxy(func(name string) string { return environment[name] })
		cases := map[string]string{
			"http://api.example/":         "http://proxy.example:3128",
			"https://api.example/":        "http://secure.example:8443",
			"http://internal.example/":    "",
			"http://a.internal.example/":  "",
			"http://x.corp.example/":      "",
			"http://corp.example/":        "",
			"http://10.1.2.3/":            "",
			"http://192.168.1.4:8100/":    "",
			"http://192.168.1.5/":         "http://proxy.example:3128",
			"http://shop.example:8080/":   "",
			"http://shop.example:9090/":   "http://proxy.example:3128",
			"http://localhost:8080/":      "",
			"http://127.0.0.1/":           "",
			"http://[::1]/":               "",
			"http://notinternal.example/": "http://proxy.example:3128",
		}
		for address, want := range cases {
			parsed, _ := url.Parse(address)
			got, err := proxy(&http.Request{URL: parsed})
			if err != nil || (got == nil) != (want == "") || got != nil && got.String() != want {
				t.Errorf("%s: proxy %v, %v, want %q", address, got, err, want)
			}
		}
		everything := environmentProxy(func(name string) string {
			return map[string]string{"HTTP_PROXY": "proxy.example", "no_proxy": "*"}[name]
		})
		parsed, _ := url.Parse("http://api.example/")
		if got, _ := everything(&http.Request{URL: parsed}); got != nil {
			t.Errorf("NO_PROXY=* uses %v", got)
		}
		none := environmentProxy(func(string) string { return "" })
		if got, _ := none(&http.Request{URL: parsed}); got != nil {
			t.Errorf("without variables: %v", got)
		}
	})

	t.Run("HTTP-015/MET-005/an HTTPS request through a proxy is sent through a tunnel and its effective request reconstructed", func(t *testing.T) {
		target := httptest.NewTLSServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
			io.WriteString(writer, "tunnelled")
		}))
		defer target.Close()
		tunnels := 0
		proxy := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
			tunnels++
			upstream, err := net.Dial("tcp", request.Host)
			if err != nil {
				writer.WriteHeader(http.StatusBadGateway)
				return
			}
			conn, _, _ := writer.(http.Hijacker).Hijack()
			io.WriteString(conn, "HTTP/1.1 200 Connection established\r\n\r\n")
			go io.Copy(upstream, conn)
			io.Copy(conn, upstream)
			conn.Close()
		}))
		defer proxy.Close()
		client := newClient(testVersion, target.Client().Transport.(*http.Transport).TLSClientConfig.RootCAs)
		response := mustDo(t, client, Request{Method: "POST", URL: target.URL + "/x", Body: []byte("body"), Options: Options{Proxy: proxy.URL}})
		text := string(response.Metrics.EffectiveRequest)
		if string(response.Body) != "tunnelled" || tunnels != 1 || !strings.HasPrefix(text, "POST /x HTTP/1.1\r\n") ||
			!strings.Contains(text, "Content-Length: 4") || !strings.HasSuffix(text, "body") {
			t.Errorf("body %q, tunnels %d, effective request:\n%s", response.Body, tunnels, text)
		}
	})
}

// testCertificate returns a certificate signed by parent, or self-signed if
// parent is nil, and its key.
func testCertificate(t *testing.T, template *x509.Certificate, parent *x509.Certificate, parentKey *ecdsa.PrivateKey) (*x509.Certificate, *ecdsa.PrivateKey, []byte) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	if parent == nil {
		parent, parentKey = template, key
	}
	der, err := x509.CreateCertificate(rand.Reader, template, parent, &key.PublicKey, parentKey)
	if err != nil {
		t.Fatal(err)
	}
	certificate, _ := x509.ParseCertificate(der)
	return certificate, key, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
}

func TestTLSOptions(t *testing.T) {
	valid := func(serial int64, name string) *x509.Certificate {
		return &x509.Certificate{SerialNumber: big.NewInt(serial), Subject: pkix.Name{CommonName: name},
			NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour)}
	}
	caTemplate := valid(1, "Test CA")
	caTemplate.IsCA, caTemplate.BasicConstraintsValid, caTemplate.KeyUsage = true, true, x509.KeyUsageCertSign
	ca, caKey, caPEM := testCertificate(t, caTemplate, nil, nil)
	serverTemplate := valid(2, "localhost")
	serverTemplate.DNSNames = []string{"localhost"}
	serverTemplate.ExtKeyUsage = []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}
	serverCertificate, serverKey, _ := testCertificate(t, serverTemplate, ca, caKey)
	clientTemplate := valid(3, "client")
	clientTemplate.ExtKeyUsage = []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}
	clientCertificate, clientKey, _ := testCertificate(t, clientTemplate, ca, caKey)
	clientPool := x509.NewCertPool()
	clientPool.AddCert(ca)

	server := httptest.NewUnstartedServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		name := "none"
		if len(request.TLS.PeerCertificates) > 0 {
			name = request.TLS.PeerCertificates[0].Subject.CommonName
		}
		io.WriteString(writer, name)
	}))
	server.TLS = &tls.Config{
		Certificates: []tls.Certificate{{Certificate: [][]byte{serverCertificate.Raw}, PrivateKey: serverKey}},
		ClientAuth:   tls.VerifyClientCertIfGiven,
		ClientCAs:    clientPool,
	}
	server.StartTLS()
	defer server.Close()
	address := strings.Replace(server.URL, "127.0.0.1", "localhost", 1)
	client := NewClient(testVersion)

	t.Run("HTTP-012/a server with a private CA is verified against the additional CA certificates", func(t *testing.T) {
		if _, err := client.Do(t.Context(), Request{Method: "GET", URL: address}); err == nil {
			t.Error("the private CA is trusted without being configured")
		}
		if response := mustDo(t, client, Request{Method: "GET", URL: address, Options: Options{RootCAs: [][]byte{caPEM}}}); string(response.Body) != "none" {
			t.Errorf("body %q", response.Body)
		}
	})

	t.Run("HTTP-013/without verification any certificate is accepted", func(t *testing.T) {
		if response := mustDo(t, client, Request{Method: "GET", URL: address, Options: Options{Insecure: true}}); string(response.Body) != "none" {
			t.Errorf("body %q", response.Body)
		}
	})

	t.Run("HTTP-014/the client certificate is presented during the handshake", func(t *testing.T) {
		certificate := &tls.Certificate{Certificate: [][]byte{clientCertificate.Raw}, PrivateKey: clientKey}
		response := mustDo(t, client, Request{Method: "GET", URL: address, Options: Options{RootCAs: [][]byte{caPEM}, Certificate: certificate}})
		if string(response.Body) != "client" {
			t.Errorf("body %q", response.Body)
		}
	})

	t.Run("HTTP-012/a CA file without certificate is refused, also with a replaced trust store", func(t *testing.T) {
		for _, tested := range []*Client{client, newClient(testVersion, x509.NewCertPool())} {
			if _, err := tested.Do(t.Context(), Request{Method: "GET", URL: address, Options: Options{RootCAs: [][]byte{[]byte("no certificate")}}}); err == nil {
				t.Error("an invalid CA file was accepted")
			}
		}
		if response := mustDo(t, newClient(testVersion, x509.NewCertPool()), Request{Method: "GET", URL: address, Options: Options{RootCAs: [][]byte{caPEM}}}); string(response.Body) != "none" {
			t.Errorf("body %q", response.Body)
		}
	})
}
