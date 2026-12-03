package app

import (
	"archive/tar"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"app/internal/diaglog"
)

const (
	draftPairLifetime = 5 * time.Minute
	draftTransferPath = "/draft"
	// Bound untrusted imports before they can consume the device's storage.
	draftMetadataLimit = 16 << 20
	draftArchiveLimit  = 1 << 30
)

var errDraftPairCode = errors.New("这不是有效的草稿导入二维码")

type draftPair struct {
	addresses   []netip.AddrPort
	token       string
	fingerprint [sha256.Size]byte
}

type draftTransferReceipt struct {
	Device           string
	Sender, Receiver netip.Addr
}

const draftDeviceHeader = "X-MyGoolApk-Device"

func (p draftPair) code() string {
	q := url.Values{
		"token": {p.token},
		"cert":  {base64.RawURLEncoding.EncodeToString(p.fingerprint[:])},
	}
	for _, address := range p.addresses {
		q.Add("address", address.String())
	}
	return "mygoolapk-draft://v1?" + q.Encode()
}

func parseDraftPair(code string) (draftPair, error) {
	var pair draftPair
	u, err := url.Parse(strings.TrimSpace(code))
	if err != nil || u.Scheme != "mygoolapk-draft" || u.Host != "v1" || u.User != nil || u.Path != "" {
		return pair, errDraftPairCode
	}
	q := u.Query()
	pair.token = q.Get("token")
	token, tokenErr := base64.RawURLEncoding.DecodeString(pair.token)
	cert, certErr := base64.RawURLEncoding.DecodeString(q.Get("cert"))
	if tokenErr != nil || len(token) != 32 || certErr != nil || len(cert) != sha256.Size {
		return pair, errDraftPairCode
	}
	copy(pair.fingerprint[:], cert)
	for _, raw := range q["address"] {
		address, err := netip.ParseAddrPort(raw)
		if err != nil || address.Port() == 0 || !isDraftLANAddress(address.Addr()) {
			return draftPair{}, errDraftPairCode
		}
		if !slices.Contains(pair.addresses, address) {
			pair.addresses = append(pair.addresses, address)
		}
	}
	if len(pair.addresses) == 0 {
		return pair, errDraftPairCode
	}
	return pair, nil
}

func isDraftLANAddress(ip netip.Addr) bool {
	return ip.IsPrivate() && ip.Zone() == ""
}

func draftLANAddresses(port uint16) ([]netip.AddrPort, error) {
	addresses, err := net.InterfaceAddrs()
	if err != nil {
		return nil, err
	}
	var result []netip.AddrPort
	for _, address := range addresses {
		prefix, err := netip.ParsePrefix(address.String())
		if err != nil || !isDraftLANAddress(prefix.Addr()) {
			continue
		}
		candidate := netip.AddrPortFrom(prefix.Addr(), port)
		if !slices.Contains(result, candidate) {
			result = append(result, candidate)
		}
	}
	// IPv4 usually has a working route even on Wi-Fi networks that advertise a ULA.
	slices.SortStableFunc(result, func(a, b netip.AddrPort) int {
		return a.Addr().BitLen() - b.Addr().BitLen()
	})
	if len(result) == 0 {
		return nil, errors.New("没有找到内网地址，请先连接局域网")
	}
	return result, nil
}

func draftTransferCertificate() (tls.Certificate, error) {
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return tls.Certificate{}, err
	}
	now := time.Now()
	cert := &x509.Certificate{
		SerialNumber: big.NewInt(1), NotBefore: now, NotAfter: now.Add(draftPairLifetime),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, cert, cert, pub, key)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}, err
}

func serveDraftTransfer(ctx context.Context, root, id string, sent func(draftTransferReceipt)) (string, error) {
	draft, err := readComposeDraft(root, id)
	if err != nil {
		return "", err
	}
	media, err := draftAttachmentHashes(*draft)
	if err != nil {
		return "", err
	}
	listener, err := net.Listen("tcp", ":0")
	if err != nil {
		return "", err
	}
	addresses, err := draftLANAddresses(uint16(listener.Addr().(*net.TCPAddr).Port))
	if err != nil {
		listener.Close()
		return "", err
	}
	cert, err := draftTransferCertificate()
	if err != nil {
		listener.Close()
		return "", err
	}
	var token [32]byte
	rand.Read(token[:])
	pair := draftPair{addresses: addresses, token: base64.RawURLEncoding.EncodeToString(token[:]),
		fingerprint: sha256.Sum256(cert.Certificate[0])}
	server := newDraftTransferServer(pair, cert, filepath.Join(root, id), *draft, media, sent)
	timer := time.AfterFunc(draftPairLifetime, func() {
		diaglog.Infof("draft transfer: pairing code expired")
		_ = server.Close()
	})
	stop := context.AfterFunc(ctx, func() { _ = server.Close() })
	diaglog.Infof("draft transfer: serving a draft with %d attachments on %d LAN addresses", len(media), len(addresses))
	go func() {
		defer timer.Stop()
		defer stop()
		if err := server.ServeTLS(listener, "", ""); !errors.Is(err, http.ErrServerClosed) {
			diaglog.Warnf("draft transfer: server: %v", err)
		}
		diaglog.Infof("draft transfer: server stopped")
	}()
	return pair.code(), nil
}

func newDraftTransferServer(pair draftPair, cert tls.Certificate, dir string, draft composeDraft, media []string, sent func(draftTransferReceipt)) *http.Server {
	var inUse atomic.Bool
	return &http.Server{
		ReadHeaderTimeout: 5 * time.Second, WriteTimeout: draftPairLifetime,
		TLSConfig: &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS13},
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			started := time.Now()
			remote, err := netip.ParseAddrPort(r.RemoteAddr)
			if err != nil || !isDraftLANAddress(remote.Addr().Unmap()) || r.Method != http.MethodGet || r.URL.Path != draftTransferPath ||
				subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+pair.token)) != 1 {
				diaglog.Warnf("draft transfer: refused %s %s from %s", r.Method, r.URL.Path, r.RemoteAddr)
				http.NotFound(w, r)
				return
			}
			if !inUse.CompareAndSwap(false, true) {
				diaglog.Warnf("draft transfer: refused a second download from %s", r.RemoteAddr)
				w.WriteHeader(http.StatusConflict)
				return
			}
			w.Header().Set("Content-Type", "application/x-tar")
			if err := writeDraftArchive(w, dir, draft, media); err != nil {
				diaglog.Warnf("draft transfer: sending to %s failed: %v", r.RemoteAddr, err)
				inUse.Store(false)
				panic(http.ErrAbortHandler)
			}
			if err := http.NewResponseController(w).Flush(); err != nil {
				diaglog.Warnf("draft transfer: sending to %s failed: %v", r.RemoteAddr, err)
				inUse.Store(false)
				return
			}
			diaglog.Infof("draft transfer: sent a draft with %d attachments to %s in %dms", len(media), r.RemoteAddr, time.Since(started).Milliseconds())
			name, _ := base64.RawURLEncoding.DecodeString(r.Header.Get(draftDeviceHeader))
			receipt := draftTransferReceipt{Device: strings.Join(strings.Fields(string(name)), " "), Receiver: remote.Addr().Unmap()}
			if local, ok := r.Context().Value(http.LocalAddrContextKey).(*net.TCPAddr); ok {
				receipt.Sender = local.AddrPort().Addr().Unmap()
			}
			sent(receipt)
		}),
	}
}

func draftAttachmentHashes(draft composeDraft) ([]string, error) {
	files := slices.Clone(draft.Pictures)
	if article := draft.Article; article != nil {
		if article.Cover != nil {
			files = append(files, *article.Cover)
		}
		for _, file := range article.Images {
			files = append(files, file)
		}
	}
	hashes := make(map[string]bool)
	for _, file := range files {
		if file.URL != "" {
			u, err := url.Parse(file.URL)
			if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
				return nil, errors.New("草稿图片链接无效")
			}
			continue
		}
		key, err := hex.DecodeString(file.Hash)
		if err != nil || len(key) != sha256.Size || hex.EncodeToString(key) != file.Hash {
			return nil, errors.New("草稿附件索引无效")
		}
		hashes[file.Hash] = true
	}
	result := make([]string, 0, len(hashes))
	for hash := range hashes {
		result = append(result, hash)
	}
	slices.Sort(result)
	return result, nil
}

func writeDraftArchive(w io.Writer, dir string, draft composeDraft, hashes []string) error {
	metadata, err := json.Marshal(draft)
	if err != nil {
		return err
	}
	archive := tar.NewWriter(w)
	if err := archive.WriteHeader(&tar.Header{Name: "draft.json", Mode: 0o600, Size: int64(len(metadata))}); err != nil {
		return err
	}
	if _, err := archive.Write(metadata); err != nil {
		return err
	}
	for _, hash := range hashes {
		if err := writeDraftAttachment(archive, dir, hash); err != nil {
			return err
		}
	}
	return archive.Close()
}

func writeDraftAttachment(archive *tar.Writer, dir, hash string) error {
	file, err := os.Open(filepath.Join(dir, hash))
	if err != nil {
		return err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return err
	}
	if err := archive.WriteHeader(&tar.Header{Name: hash, Mode: 0o600, Size: info.Size()}); err != nil {
		return err
	}
	_, err = io.Copy(archive, file)
	return err
}

func fetchDraftTransfer(ctx context.Context, pair draftPair, root, device string) error {
	ctx, cancel := context.WithTimeout(ctx, draftPairLifetime)
	defer cancel()
	transport := &http.Transport{
		DialContext:           (&net.Dialer{Timeout: 3 * time.Second}).DialContext,
		TLSHandshakeTimeout:   4 * time.Second,
		ResponseHeaderTimeout: 5 * time.Second,
		TLSClientConfig: &tls.Config{
			MinVersion: tls.VersionTLS13,
			// Trust only the temporary certificate identified in the scanned code.
			InsecureSkipVerify: true,
			VerifyConnection: func(c tls.ConnectionState) error {
				if sha256.Sum256(c.PeerCertificates[0].Raw) != pair.fingerprint {
					return errors.New("桌面端证书与二维码不匹配")
				}
				return nil
			},
		},
	}
	defer transport.CloseIdleConnections()
	for _, address := range pair.addresses {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://"+address.String()+draftTransferPath, nil)
		if err != nil {
			return errDraftPairCode
		}
		req.Header.Set("Authorization", "Bearer "+pair.token)
		req.Header.Set(draftDeviceHeader, base64.RawURLEncoding.EncodeToString([]byte(device)))
		// RoundTrip sends only to the scanned address, without proxies or redirects.
		resp, err := transport.RoundTrip(req)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			diaglog.Warnf("draft transfer: %s unreachable: %v", address, err)
			continue
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			diaglog.Warnf("draft transfer: %s answered HTTP %d", address, resp.StatusCode)
			return errors.New("二维码已失效，请在桌面端重新生成")
		}
		diaglog.Infof("draft transfer: receiving from %s", address)
		return importDraftArchive(ctx, root, resp.Body)
	}
	return errors.New("无法连接桌面端，请确认两台设备在同一内网，并保持二维码打开")
}

func importDraftArchive(ctx context.Context, root string, source io.Reader) error {
	archive := tar.NewReader(io.LimitReader(source, draftArchiveLimit))
	header, err := archive.Next()
	if err != nil || header.Name != "draft.json" || header.Typeflag != tar.TypeReg || header.Size > draftMetadataLimit {
		return errors.New("无法读取桌面端草稿")
	}
	data, err := io.ReadAll(archive)
	if err != nil {
		return err
	}
	draft, err := decodeComposeDraft(data)
	if err != nil {
		return err
	}
	media, err := draftAttachmentHashes(*draft)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(root, 0o700); err != nil {
		return err
	}
	staging, err := os.MkdirTemp(root, ".import-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(staging)
	for _, hash := range media {
		header, err := archive.Next()
		if err != nil || header.Typeflag != tar.TypeReg || header.Name != hash {
			return errors.New("草稿图片不完整")
		}
		if err := importDraftAttachment(archive, staging, hash); err != nil {
			return err
		}
	}
	if _, err := archive.Next(); err != io.EOF {
		return errors.New("草稿传输不完整")
	}
	draft.ID, draft.Updated = rand.Text(), time.Now()
	data, err = json.Marshal(draft)
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(staging, "draft.json"), data, 0o600); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return os.Rename(staging, filepath.Join(root, draft.ID))
}

func importDraftAttachment(in io.Reader, dir, hash string) error {
	out, err := os.Create(filepath.Join(dir, hash))
	if err != nil {
		return err
	}
	digest := sha256.New()
	_, err = io.Copy(io.MultiWriter(out, digest), in)
	if err := errors.Join(err, out.Close()); err != nil {
		return err
	}
	if hex.EncodeToString(digest.Sum(nil)) != hash {
		return errors.New("草稿图片校验失败")
	}
	return nil
}
