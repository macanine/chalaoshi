package security

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"
)

// EnvelopePepper is a shared client/server obfuscation constant combined with the
// server-signed IP-bound ephemeral ticket and client fingerprint to derive the AES-256-GCM key.
const EnvelopePepper = "zju::cl2::qizhen::9f4a7c2e1b8d"

type NonceStore struct {
	mu    sync.Mutex
	items map[string]int64
}

func NewNonceStore() *NonceStore {
	return &NonceStore{items: make(map[string]int64, 1024)}
}

// CheckAndMark returns false if nonce was already seen within TTL (replay attack).
func (ns *NonceStore) CheckAndMark(nonce string, ttl time.Duration) bool {
	if len(nonce) < 8 || len(nonce) > 96 {
		return false
	}
	now := time.Now().UnixMilli()
	exp := now + ttl.Milliseconds()

	ns.mu.Lock()
	defer ns.mu.Unlock()

	if len(ns.items) > 10000 {
		for k, v := range ns.items {
			if v <= now {
				delete(ns.items, k)
			}
		}
	}
	if prevExp, exists := ns.items[nonce]; exists && prevExp > now {
		return false
	}
	ns.items[nonce] = exp
	return true
}

// ChannelGuard issues IP-bound expiring HMAC tickets and decrypts AES-256-GCM dispatch envelopes.
type ChannelGuard struct {
	secret []byte
	nonces *NonceStore
}

func NewChannelGuard(salt string) *ChannelGuard {
	h := sha256.Sum256([]byte("channel-guard:" + salt))
	return &ChannelGuard{
		secret: h[:],
		nonces: NewNonceStore(),
	}
}

// IssueTicket mints a short-lived opaque ticket bound to client IP + fingerprint.
// Format: base64url(expUnix|ipHash8|fpHash8|rand8).base64url(hmac16)
func (g *ChannelGuard) IssueTicket(clientIP, fp string, ttl time.Duration) (string, int64) {
	exp := time.Now().Add(ttl).Unix()
	ipTag := shortHash(clientIP, g.secret)
	fpTag := shortHash(fp, g.secret)
	rnd := make([]byte, 8)
	_, _ = rand.Read(rnd)

	payload := fmt.Sprintf("%d|%s|%s|%s", exp, ipTag, fpTag, base64.RawURLEncoding.EncodeToString(rnd))
	pEnc := base64.RawURLEncoding.EncodeToString([]byte(payload))
	sig := g.sign(pEnc)
	return pEnc + "." + sig, exp
}

func (g *ChannelGuard) verifyTicket(ticket, clientIP, fp string) error {
	parts := strings.Split(ticket, ".")
	if len(parts) != 2 {
		return errors.New("无效的会话凭证")
	}
	pEnc, sig := parts[0], parts[1]
	expectedSig := g.sign(pEnc)
	if !hmac.Equal([]byte(sig), []byte(expectedSig)) {
		return errors.New("会话凭证签名无效")
	}
	raw, err := base64.RawURLEncoding.DecodeString(pEnc)
	if err != nil {
		return errors.New("会话凭证格式错误")
	}
	fields := strings.Split(string(raw), "|")
	if len(fields) != 4 {
		return errors.New("会话凭证字段无效")
	}
	exp, err := strconv.ParseInt(fields[0], 10, 64)
	if err != nil || time.Now().Unix() > exp {
		return errors.New("会话凭证已过期，请重试")
	}
	if fields[1] != shortHash(clientIP, g.secret) {
		return errors.New("网络环境已变化，请刷新重试")
	}
	if fields[2] != shortHash(fp, g.secret) {
		return errors.New("设备校验不匹配，请刷新重试")
	}
	return nil
}

type DispatchEnvelope struct {
	Op    string          `json:"op"`
	Ts    int64           `json:"ts"`
	Nonce string          `json:"n"`
	Data  json.RawMessage `json:"d"`
}

// OpenEnvelope verifies the IP-bound ticket, derives the AES-256-GCM key, decrypts the payload,
// checks clock skew (+/- 180s) and rejects replayed nonces.
func (g *ChannelGuard) OpenEnvelope(ticket, cipherB64, clientIP, fp string) (*DispatchEnvelope, error) {
	if err := g.verifyTicket(ticket, clientIP, fp); err != nil {
		return nil, err
	}

	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(cipherB64))
	if err != nil {
		return nil, errors.New("加密载荷编码无效")
	}
	if len(raw) < 12+16 {
		return nil, errors.New("加密载荷长度无效")
	}

	key := sha256.Sum256([]byte(ticket + "|" + fp + "|" + EnvelopePepper))
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return nil, errors.New("解密初始化失败")
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, errors.New("解密模式异常")
	}

	iv := raw[:12]
	ct := raw[12:]
	plain, err := gcm.Open(nil, iv, ct, []byte(ticket))
	if err != nil {
		return nil, errors.New("载荷校验失败")
	}

	var env DispatchEnvelope
	if err := json.Unmarshal(plain, &env); err != nil {
		return nil, errors.New("载荷内容格式无效")
	}

	nowMs := time.Now().UnixMilli()
	skew := nowMs - env.Ts
	if skew < 0 {
		skew = -skew
	}
	if skew > 180_000 {
		return nil, errors.New("请求时间已过期，请重试")
	}
	if !g.nonces.CheckAndMark(env.Nonce, 5*time.Minute) {
		return nil, errors.New("重复请求已被拦截")
	}
	return &env, nil
}

func (g *ChannelGuard) sign(data string) string {
	mac := hmac.New(sha256.New, g.secret)
	mac.Write([]byte(data))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil)[:16])
}

func shortHash(v string, key []byte) string {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(v))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil)[:8])
}
