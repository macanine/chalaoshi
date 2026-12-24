package security

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode"

	"github.com/mozillazg/go-pinyin"
)

var pinyinArgs = func() pinyin.Args {
	a := pinyin.NewArgs()
	a.Style = pinyin.Normal
	return a
}()

// SurnamePinyin overrides default go-pinyin readings for common Chinese polyphone surnames.
var SurnamePinyin = map[rune]string{
	'曾': "zeng",
	'单': "shan",
	'仇': "qiu",
	'解': "xie",
	'区': "ou",
	'查': "zha",
	'乐': "yue",
	'盖': "ge",
	'朴': "piao",
	'缪': "miao",
	'种': "chong",
	'柏': "bo",
	'折': "she",
	'翟': "di",
	'覃': "qin",
	'繁': "po",
	'任': "ren",
	'沈': "shen",
	'华': "hua",
	'宁': "ning",
	'纪': "ji",
	'曲': "qu",
	'盛': "sheng",
	'应': "ying",
	'俞': "yu",
	'於': "yu",
	'褚': "chu",
	'佘': "she",
	'谌': "chen",
	'秘': "bi",
	'洗': "xian",
	'冼': "xian",
	'员': "yun",
	'祭': "zhai",
	'黑': "he",
	'乜': "nie",
	'阚': "kan",
	'薄': "bo",
	'藏': "zang",
	'重': "chong",
	'宿': "su",
	'尉': "yu",
	'万': "wan",
	'长': "zhang",
	'朝': "chao",
	'过': "guo",
	'都': "du",
	'贾': "jia",
	'费': "fei",
	'葛': "ge",
	'陆': "lu",
}

// NamePinyin returns full concatenated lowercase pinyin and initials for Chinese/English names.
// Examples:
//   - "陈建海" -> ("chenjianhai", "cjh")
//   - "曾超"   -> ("zengchao", "zc")
//   - "Mario Circelli" -> ("mariocircelli", "mc")
func NamePinyin(name string) (full string, initials string) {
	var f, ini strings.Builder
	seenHan := false
	inLatinWord := false
	for _, r := range name {
		if unicode.Is(unicode.Han, r) {
			inLatinWord = false
			var syl string
			if !seenHan {
				if ov, ok := SurnamePinyin[r]; ok {
					syl = ov
				}
			}
			if syl == "" {
				py := pinyin.SinglePinyin(r, pinyinArgs)
				if len(py) > 0 && py[0] != "" {
					syl = py[0]
				}
			}
			seenHan = true
			if syl != "" {
				f.WriteString(syl)
				ini.WriteByte(syl[0])
			}
		} else if unicode.IsLetter(r) || unicode.IsDigit(r) {
			lr := unicode.ToLower(r)
			f.WriteRune(lr)
			if !inLatinWord {
				ini.WriteRune(lr)
				inLatinWord = true
			}
		} else {
			inLatinWord = false
		}
	}
	return f.String(), ini.String()
}

// ClientIP extracts the real client IP respecting Cloudflare or reverse-proxy right-most hop.
func ClientIP(r *http.Request, trustProxy bool) string {
	if trustProxy {
		if cf := strings.TrimSpace(r.Header.Get("CF-Connecting-IP")); cf != "" {
			return cf
		}
		if xff := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); xff != "" {
			parts := strings.Split(xff, ",")
			for i := len(parts) - 1; i >= 0; i-- {
				p := strings.TrimSpace(parts[i])
				if p != "" {
					return p
				}
			}
		}
		if xr := strings.TrimSpace(r.Header.Get("X-Real-IP")); xr != "" {
			return xr
		}
	}
	host, _, err := net.SplitHostPort(strings.TrimSpace(r.RemoteAddr))
	if err == nil && host != "" {
		return host
	}
	if r.RemoteAddr != "" {
		return r.RemoteAddr
	}
	return "127.0.0.1"
}

// VoterHash derives a non-reversible anonymous identity hash from client IP + optional browser fingerprint.
// Never stores IP or raw fingerprint in the database.
func VoterHash(r *http.Request, salt string, trustProxy bool) string {
	ip := ClientIP(r, trustProxy)
	fp := strings.TrimSpace(r.Header.Get("X-Client-FP"))
	if len(fp) > 128 {
		fp = fp[:128]
	}
	ua := r.UserAgent()
	if len(ua) > 160 {
		ua = ua[:160]
	}
	mac := hmac.New(sha256.New, []byte(salt))
	if fp != "" {
		// Combine client fingerprint with /24 subnet or full IPv6 prefix for balanced anti-spam + network mobility
		mac.Write([]byte("fp:" + fp + "|ip:" + normalizeIPSubnet(ip)))
	} else {
		mac.Write([]byte("ip:" + ip + "|ua:" + ua))
	}
	return hex.EncodeToString(mac.Sum(nil))[:32]
}

func normalizeIPSubnet(ipStr string) string {
	ip := net.ParseIP(ipStr)
	if ip == nil {
		return ipStr
	}
	if v4 := ip.To4(); v4 != nil {
		return v4.Mask(net.CIDRMask(24, 32)).String()
	}
	return ip.Mask(net.CIDRMask(48, 128)).String()
}

// TurnstileVerifier validates Cloudflare Turnstile tokens when configured.
type TurnstileVerifier struct {
	secret string
	client *http.Client
}

func NewTurnstileVerifier(secret string) *TurnstileVerifier {
	return &TurnstileVerifier{
		secret: strings.TrimSpace(secret),
		client: &http.Client{Timeout: 5 * time.Second},
	}
}

func (v *TurnstileVerifier) Enabled() bool {
	return v.secret != ""
}

type turnstileResp struct {
	Success    bool     `json:"success"`
	ErrorCodes []string `json:"error-codes"`
}

func (v *TurnstileVerifier) Verify(ctx context.Context, token, remoteIP string) (bool, string) {
	if !v.Enabled() {
		return true, ""
	}
	token = strings.TrimSpace(token)
	if token == "" {
		return false, "请先完成人机验证"
	}
	form := url.Values{}
	form.Set("secret", v.secret)
	form.Set("response", token)
	if remoteIP != "" {
		form.Set("remoteip", remoteIP)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://challenges.cloudflare.com/turnstile/v0/siteverify", strings.NewReader(form.Encode()))
	if err != nil {
		return false, "人机验证服务异常"
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := v.client.Do(req)
	if err != nil {
		return false, "人机验证连接超时，请重试"
	}
	defer resp.Body.Close()

	var tr turnstileResp
	if err := json.NewDecoder(resp.Body).Decode(&tr); err != nil {
		return false, "人机验证响应无效"
	}
	if !tr.Success {
		return false, "人机验证未通过，请刷新后重试"
	}
	return true, ""
}

// CleanText strips ASCII control characters (except newline/tab) and trims whitespace.
func CleanText(s string, maxRunes int) string {
	var b strings.Builder
	count := 0
	for _, r := range strings.TrimSpace(s) {
		if r == '\r' {
			continue
		}
		if r < 32 && r != '\n' && r != '\t' {
			continue
		}
		b.WriteRune(r)
		count++
		if maxRunes > 0 && count >= maxRunes {
			break
		}
	}
	return strings.TrimSpace(b.String())
}
