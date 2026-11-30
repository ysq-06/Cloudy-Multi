package music

// Redact 把凭据之类的东西处理成可以打进日志的样子：
// 长度超过 8 的只留前 4 位，短于等于 8 的一律不显示。
//
// 见 REQ-007 AC-7.2。任何凭据、设备标识在输出前都要过这个函数。
func Redact(s string) string {
	if s == "" {
		return ""
	}
	if len(s) <= 8 {
		return "…"
	}
	return s[:4] + "…"
}
