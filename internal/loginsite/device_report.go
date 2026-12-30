// device_report.go 官方桌面端登录态设备画像头（X-Device-Id / X-Channel-Device-Id /
// X-Device-Name / X-Device-Id-List）取值来源，与聊天运行期 device 画像分离、各管各的来源。
//
// 依据（多仓独立交叉核实官方源码与真机抓包）：
//   - 官方 WorkBuddy 5.13.2 HTTP Toolkit 真机抓包（magicapple123/workbuddy-shift #159 EvanBlueblue）：
//     POST /v2/plugin/auth/state 带 X-Device-Id == X-Channel-Device-Id、X-Device-Name（URL 编码）、
//     X-Device-Id-List={"qimei36":...}；GET /auth/token 不带这组头。
//   - 官方 main/server.js device-report 出站头（yreidev docs/official-client.md、turing-bridge 源码对照）：
//     device_id 为 getStableDeviceId() 持久化小写 UUID（优先 ~/.workbuddy/device-id 或已存文件，不随请求重生成）；
//     encodeDeviceNameHeader 对 hostname 截 64 字符后 encodeURIComponent（故空格是 %20，不是未编码中文/空格）。
//   - X-Device-Id-List（qimei36）仅来自 WorkbuddyAuthStateHeaderProvider → 只发在 /auth/state，且拿不到省略不伪造。
package loginsite

import (
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"

	"github.com/misakano7545/workbuddy2api-panel/internal/safefile"
)

var qimeiSafeRe = regexp.MustCompile(`^[A-Za-z0-9_-]{16,64}$`)

var (
	persistDevOnce sync.Once
	persistDevID   string
)

// StableLoginDeviceID 返回网关自己的稳定小写设备标识（跨请求、跨重启恒定）：
//  1. 环境变量 CODEBUDDY_DEVICE_ID / WORKBUDDY_DEVICE_ID（显式配置优先，便于运维对齐同机桌面端）；
//  2. 已安装官方桌面端时直接沿用它的 ~/.workbuddy/device-id（同机同设备指纹一致）；
//  3. 网关数据配置目录下的 login-device-id 持久化文件（首次生成 UUIDv4 原子落盘，进程内 Once 缓存）。
func StableLoginDeviceID() string {
	for _, k := range []string{"CODEBUDDY_DEVICE_ID", "WORKBUDDY_DEVICE_ID"} {
		if v := strings.ToLower(strings.TrimSpace(os.Getenv(k))); v != "" {
			return v
		}
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		if b, err := os.ReadFile(filepath.Join(home, ".workbuddy", "device-id")); err == nil {
			if v := strings.ToLower(strings.TrimSpace(string(b))); v != "" {
				return v
			}
		}
	}
	persistDevOnce.Do(func() {
		dir := ""
		if cfgDir, err := os.UserConfigDir(); err == nil && cfgDir != "" {
			dir = filepath.Join(cfgDir, "workbuddy2api-panel")
		} else if home, err := os.UserHomeDir(); err == nil && home != "" {
			dir = filepath.Join(home, ".workbuddy2api-panel")
		}
		if dir != "" {
			p := filepath.Join(dir, "login-device-id")
			if b, err := os.ReadFile(p); err == nil {
				if v := strings.ToLower(strings.TrimSpace(string(b))); v != "" {
					persistDevID = v
					return
				}
			}
		}
		persistDevID = strings.ToLower(NewLoginSessionID())
		if dir != "" && persistDevID != "" {
			_ = os.MkdirAll(dir, 0o700)
			_ = safefile.Write(filepath.Join(dir, "login-device-id"), []byte(persistDevID+"\n"), 0o600)
		}
	})
	return persistDevID
}

// encodeDeviceName 复刻官方 encodeDeviceNameHeader：去首尾空白、最多 64 个字符、URL 百分比编码。
func encodeDeviceName(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	r := []rune(s)
	if len(r) > 64 {
		s = string(r[:64])
	}
	return url.PathEscape(s)
}

// localQimei36 读取本机真实 qimei36（绝不编造）：env 优先（显式设 0/off/false 表示关闭并禁用文件回落），
// 否则读官方桌面端 ~/.workbuddy/qimei-cache.json 的 qimei36 字段。
func localQimei36() string {
	for _, k := range []string{"CODEBUDDY_QIMEI36", "WORKBUDDY_QIMEI36"} {
		if raw, ok := os.LookupEnv(k); ok {
			v := strings.TrimSpace(raw)
			if v == "" || strings.EqualFold(v, "0") || strings.EqualFold(v, "off") || strings.EqualFold(v, "false") || strings.EqualFold(v, "no") {
				return ""
			}
			if qimeiSafeRe.MatchString(v) {
				return v
			}
			return ""
		}
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	b, err := os.ReadFile(filepath.Join(home, ".workbuddy", "qimei-cache.json"))
	if err != nil {
		return ""
	}
	var m struct {
		Qimei36 string `json:"qimei36"`
	}
	if json.Unmarshal(b, &m) != nil {
		return ""
	}
	q := strings.TrimSpace(m.Qimei36)
	if qimeiSafeRe.MatchString(q) {
		return q
	}
	return ""
}

// CNAuthStateDeviceHeaders 返回国内版 POST /auth/state 附加的设备画像头。
// 所有取值均为「真实本机/持久来源」；取不到的主机名或 qimei36 对应头直接省略，绝不填假常量。
func CNAuthStateDeviceHeaders() map[string]string {
	out := map[string]string{}
	if id := strings.TrimSpace(StableLoginDeviceID()); id != "" {
		out["X-Device-Id"] = id
		out["X-Channel-Device-Id"] = id
	}
	if host, err := os.Hostname(); err == nil {
		if name := encodeDeviceName(host); name != "" {
			out["X-Device-Name"] = name
		}
	}
	if q := localQimei36(); q != "" {
		if b, err := json.Marshal(map[string]string{"qimei36": q}); err == nil {
			out["X-Device-Id-List"] = string(b)
		}
	}
	return out
}
