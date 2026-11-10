// Package s3test is a small S3-compatible server for tests (path-style).
//
// It authenticates every request the way S3 does: the AWS SigV4 signature of
// header-signed requests and of presigned URLs is recomputed with the real
// secret (using the AWS SDK signer) and compared, and presigned URLs are
// rejected after they expire. Objects live in memory. Test support only —
// never imported by production code.
package s3test

import (
	"bytes"
	"context"
	"encoding/pem"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	v4 "github.com/aws/aws-sdk-go-v2/aws/signer/v4"
	"github.com/aws/aws-sdk-go-v2/credentials"
)

// Fixed test identity.
const (
	AccessKey = "VMTESTACCESSKEY0001"
	SecretKey = "vmtest/secret/key/0123456789abcdefghij"
	Region    = "us-east-1"
)

// Object is a stored object with the headers it was written with.
type Object struct {
	Data        []byte
	ContentType string
	// SSE is the x-amz-server-side-encryption header sent on upload.
	SSE string
}

// Server is an in-memory S3 endpoint.
type Server struct {
	*httptest.Server
	Bucket string
	// Now is the server clock (presigned URL expiry); defaults to time.Now.
	Now func() time.Time

	mu      sync.Mutex
	objects map[string]Object
	// Rejected counts requests refused for bad or expired signatures.
	Rejected int
}

// New starts a server holding one bucket.
func New(bucket string) *Server {
	s := &Server{Bucket: bucket, Now: time.Now, objects: map[string]Object{}}
	s.Server = httptest.NewServer(http.HandlerFunc(s.serve))
	return s
}

// Credentials returns the provider matching the server's keys.
func Credentials() aws.CredentialsProvider {
	return credentials.NewStaticCredentialsProvider(AccessKey, SecretKey, "")
}

// Get returns a stored object.
func (s *Server) Get(key string) (Object, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	o, ok := s.objects[key]
	return o, ok
}

// Keys lists stored keys.
func (s *Server) Keys() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]string, 0, len(s.objects))
	for k := range s.objects {
		out = append(out, k)
	}
	return out
}

type s3Error struct {
	XMLName xml.Name `xml:"Error"`
	Code    string   `xml:"Code"`
	Message string   `xml:"Message"`
}

func writeErr(w http.ResponseWriter, status int, code, msg string) {
	w.Header().Set("Content-Type", "application/xml")
	w.WriteHeader(status)
	_ = xml.NewEncoder(w).Encode(s3Error{Code: code, Message: msg})
}

func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		writeErr(w, 400, "IncompleteBody", err.Error())
		return
	}
	if code, msg := s.authenticate(r, body); code != "" {
		s.mu.Lock()
		s.Rejected++
		s.mu.Unlock()
		writeErr(w, http.StatusForbidden, code, msg)
		return
	}
	path := strings.TrimPrefix(r.URL.Path, "/")
	bucket, key, _ := strings.Cut(path, "/")
	if bucket != s.Bucket {
		writeErr(w, http.StatusNotFound, "NoSuchBucket", "The specified bucket does not exist")
		return
	}
	switch {
	case key == "" && r.Method == http.MethodHead:
		w.WriteHeader(http.StatusOK)
	case key != "" && r.Method == http.MethodPut:
		s.mu.Lock()
		s.objects[key] = Object{Data: body, ContentType: r.Header.Get("Content-Type"), SSE: r.Header.Get("X-Amz-Server-Side-Encryption")}
		s.mu.Unlock()
		w.Header().Set("ETag", fmt.Sprintf(`"%x"`, len(body)))
		w.WriteHeader(http.StatusOK)
	case key != "" && (r.Method == http.MethodGet || r.Method == http.MethodHead):
		o, ok := s.Get(key)
		if !ok {
			writeErr(w, http.StatusNotFound, "NoSuchKey", "The specified key does not exist.")
			return
		}
		q := r.URL.Query()
		ct := o.ContentType
		if v := q.Get("response-content-type"); v != "" {
			ct = v
		}
		w.Header().Set("Content-Type", ct)
		if v := q.Get("response-content-disposition"); v != "" {
			w.Header().Set("Content-Disposition", v)
		}
		http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(o.Data))
	case key != "" && r.Method == http.MethodDelete:
		s.mu.Lock()
		delete(s.objects, key)
		s.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	default:
		writeErr(w, http.StatusNotImplemented, "NotImplemented", r.Method+" "+r.URL.Path)
	}
}

// authenticate verifies the request's SigV4 signature (header or presigned).
func (s *Server) authenticate(r *http.Request, body []byte) (code, msg string) {
	signer := v4.NewSigner(func(o *v4.SignerOptions) { o.DisableURIPathEscaping = true })
	creds := aws.Credentials{AccessKeyID: AccessKey, SecretAccessKey: SecretKey}
	ctx := context.Background()
	q := r.URL.Query()

	if sig := q.Get("X-Amz-Signature"); sig != "" {
		if !strings.HasPrefix(q.Get("X-Amz-Credential"), AccessKey+"/") {
			return "InvalidAccessKeyId", "unknown access key"
		}
		at, err := time.Parse("20060102T150405Z", q.Get("X-Amz-Date"))
		if err != nil {
			return "AuthorizationQueryParametersError", "bad X-Amz-Date"
		}
		secs, err := strconv.Atoi(q.Get("X-Amz-Expires"))
		if err != nil {
			return "AuthorizationQueryParametersError", "bad X-Amz-Expires"
		}
		if s.Now().After(at.Add(time.Duration(secs) * time.Second)) {
			return "AccessDenied", "Request has expired"
		}
		re := url.Values{}
		for k, v := range q {
			switch k {
			case "X-Amz-Signature", "X-Amz-Algorithm", "X-Amz-Credential", "X-Amz-Date", "X-Amz-SignedHeaders":
			default:
				re[k] = v
			}
		}
		req, _ := http.NewRequest(r.Method, "http://"+r.Host+r.URL.EscapedPath()+"?"+re.Encode(), nil)
		u, _, err := signer.PresignHTTP(ctx, creds, req, "UNSIGNED-PAYLOAD", "s3", Region, at)
		if err != nil {
			return "SignatureDoesNotMatch", err.Error()
		}
		want, _ := url.Parse(u)
		if want.Query().Get("X-Amz-Signature") != sig {
			return "SignatureDoesNotMatch", "presigned signature mismatch"
		}
		return "", ""
	}

	auth := r.Header.Get("Authorization")
	if !strings.HasPrefix(auth, "AWS4-HMAC-SHA256 ") {
		return "AccessDenied", "missing signature"
	}
	parts := map[string]string{}
	for _, p := range strings.Split(strings.TrimPrefix(auth, "AWS4-HMAC-SHA256 "), ",") {
		k, v, _ := strings.Cut(strings.TrimSpace(p), "=")
		parts[k] = v
	}
	if !strings.HasPrefix(parts["Credential"], AccessKey+"/") {
		return "InvalidAccessKeyId", "unknown access key"
	}
	at, err := time.Parse("20060102T150405Z", r.Header.Get("X-Amz-Date"))
	if err != nil {
		return "AccessDenied", "bad X-Amz-Date"
	}
	payload := r.Header.Get("X-Amz-Content-Sha256")
	req, _ := http.NewRequest(r.Method, "http://"+r.Host+r.URL.RequestURI(), bytes.NewReader(body))
	req.ContentLength = r.ContentLength
	for _, h := range strings.Split(parts["SignedHeaders"], ";") {
		switch h {
		case "host", "content-length":
		default:
			req.Header[http.CanonicalHeaderKey(h)] = r.Header.Values(h)
		}
	}
	if err := signer.SignHTTP(ctx, creds, req, payload, "s3", Region, at); err != nil {
		return "SignatureDoesNotMatch", err.Error()
	}
	if !strings.HasSuffix(req.Header.Get("Authorization"), "Signature="+parts["Signature"]) {
		return "SignatureDoesNotMatch", "header signature mismatch"
	}
	return "", ""
}

// NewTLS starts an HTTPS server (production rules require https endpoints).
// CertPEM returns its certificate for AWS_CA_BUNDLE.
func NewTLS(bucket string) *Server {
	s := &Server{Bucket: bucket, Now: time.Now, objects: map[string]Object{}}
	s.Server = httptest.NewTLSServer(http.HandlerFunc(s.serve))
	return s
}

// CertPEM returns the TLS server certificate in PEM form.
func (s *Server) CertPEM() []byte {
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: s.Certificate().Raw})
}
