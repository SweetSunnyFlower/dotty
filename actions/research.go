package actions

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"go.laravel.com/httpclient"
	"go.laravel.com/mail"
	"golang.org/x/net/html"

	"app/services"
)

type searchResult struct {
	Title   string  `json:"title"`
	URL     string  `json:"url"`
	Snippet string  `json:"snippet"`
	Engine  *string `json:"engine"`
}

func searchWeb(ctx context.Context, query string, limit int) (any, error) {
	base := strings.TrimRight(strings.TrimSpace(services.From(ctx).SearchURL), "/")
	if base == "" {
		return map[string]any{"ok": false, "error": "网页搜索尚未配置，请设置 SEARXNG_URL。"}, nil
	}
	if limit < 1 {
		limit = 6
	}
	if limit > 10 {
		limit = 10
	}
	values := url.Values{}
	values.Set("q", query)
	values.Set("format", "json")
	values.Set("safesearch", "1")
	if engines := strings.TrimSpace(services.From(ctx).SearchEngines); engines != "" {
		values.Set("engines", engines)
	}
	response, err := httpclient.AcceptJSON().
		UserAgent("Dotty/1.0").
		Timeout(15*time.Second).
		Query(values).
		Get(ctx, base+"/search")
	if err != nil {
		return map[string]any{"ok": false, "error": "SearXNG 请求失败，请检查搜索服务是否运行。"}, nil
	}
	if !response.Successful() {
		return map[string]any{"ok": false, "error": fmt.Sprintf("SearXNG 返回状态码 %d。", response.Status)}, nil
	}
	payload, err := response.JSON[struct {
		Results []struct {
			Title   string `json:"title"`
			URL     string `json:"url"`
			Content string `json:"content"`
			Engine  string `json:"engine"`
		} `json:"results"`
	}]()
	if err != nil {
		return map[string]any{"ok": false, "error": "SearXNG 返回了无法解析的数据。"}, nil
	}
	results := make([]searchResult, 0, limit)
	for _, item := range payload.Results {
		if item.Title == "" || item.URL == "" {
			continue
		}
		var engine *string
		if item.Engine != "" {
			value := item.Engine
			engine = &value
		}
		results = append(results, searchResult{
			Title: item.Title, URL: item.URL,
			Snippet: truncateRunes(item.Content, 500), Engine: engine,
		})
		if len(results) == limit {
			break
		}
	}
	return map[string]any{"ok": true, "query": query, "results": results}, nil
}

func extractPage(ctx context.Context, rawURL string, maxChars int) (any, error) {
	if maxChars < 500 {
		maxChars = 500
	}
	if maxChars > 30000 {
		maxChars = 30000
	}
	parsed, err := validatePublicURL(ctx, rawURL)
	if err != nil {
		return map[string]any{"ok": false, "error": err.Error()}, nil
	}
	request := httpclient.Accept("text/html,application/xhtml+xml,text/plain").
		UserAgent("Dotty/1.0 (+research bot)").
		Timeout(20 * time.Second).
		Transport(publicTransport()).
		CheckRedirect(func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return fmt.Errorf("重定向次数过多")
			}
			_, err := validatePublicURL(req.Context(), req.URL.String())
			return err
		})
	response, err := request.Stream(ctx, http.MethodGet, parsed.String())
	if err != nil {
		return map[string]any{"ok": false, "error": "读取网页失败：" + err.Error()}, nil
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return map[string]any{"ok": false, "error": fmt.Sprintf("网页返回状态码 %d。", response.StatusCode)}, nil
	}
	raw, err := io.ReadAll(io.LimitReader(response.Body, 2_000_001))
	if err != nil {
		return nil, err
	}
	if len(raw) > 2_000_000 {
		return map[string]any{"ok": false, "error": "网页过大，无法提取正文。"}, nil
	}
	title, text := extractHTMLText(string(raw))
	if !strings.Contains(strings.ToLower(response.Header.Get("Content-Type")), "html") &&
		!strings.HasPrefix(strings.TrimSpace(string(raw)), "<") {
		text = string(raw)
	}
	clean := strings.Join(strings.Fields(text), " ")
	truncated := len([]rune(clean)) > maxChars
	return map[string]any{
		"ok": true, "url": response.Request.URL.String(),
		"title": truncateRunes(title, 300), "text": truncateRunes(clean, maxChars),
		"truncated": truncated,
	}, nil
}

func extractHTMLText(raw string) (string, string) {
	document, err := html.Parse(strings.NewReader(raw))
	if err != nil {
		return "", raw
	}
	title := ""
	var builder strings.Builder
	var walk func(*html.Node)
	walk = func(node *html.Node) {
		if node.Type == html.ElementNode {
			switch strings.ToLower(node.Data) {
			case "script", "style", "noscript", "svg":
				return
			case "title":
				if node.FirstChild != nil {
					title = node.FirstChild.Data
				}
			}
		}
		if node.Type == html.TextNode {
			builder.WriteString(node.Data)
			builder.WriteByte(' ')
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	walk(document)
	return strings.TrimSpace(title), builder.String()
}

func validatePublicURL(ctx context.Context, raw string) (*url.URL, error) {
	parsed, err := url.Parse(raw)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return nil, fmt.Errorf("只允许 http 和 https URL。")
	}
	host := strings.ToLower(parsed.Hostname())
	if host == "localhost" || strings.HasSuffix(host, ".localhost") || strings.HasSuffix(host, ".internal") {
		return nil, fmt.Errorf("不允许访问私有网络地址。")
	}
	if ip, err := netip.ParseAddr(host); err == nil {
		if privateAddress(ip) {
			return nil, fmt.Errorf("不允许访问私有网络地址。")
		}
		return parsed, nil
	}
	addresses, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil || len(addresses) == 0 {
		return nil, fmt.Errorf("无法解析目标主机。")
	}
	for _, address := range addresses {
		ip, ok := netip.AddrFromSlice(address.IP)
		if !ok || privateAddress(ip) {
			return nil, fmt.Errorf("不允许访问私有网络地址。")
		}
	}
	return parsed, nil
}

func privateAddress(ip netip.Addr) bool {
	ip = ip.Unmap()
	return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
		ip.IsUnspecified() || ip.IsMulticast() || (ip.Is4() && net.IP(ip.AsSlice()).IsPrivate())
}

func publicTransport() *http.Transport {
	dialer := &net.Dialer{Timeout: 15 * time.Second}
	return &http.Transport{
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(address)
			if err != nil {
				return nil, err
			}
			addresses, err := net.DefaultResolver.LookupIPAddr(ctx, host)
			if err != nil {
				return nil, err
			}
			for _, candidate := range addresses {
				ip, ok := netip.AddrFromSlice(candidate.IP)
				if !ok || privateAddress(ip) {
					continue
				}
				return dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
			}
			return nil, fmt.Errorf("目标地址不是公网地址")
		},
	}
}

var pricePattern = regexp.MustCompile(`(?i)(?:US\$|\$|€|£|¥|CNY|USD|EUR|GBP)\s?\d[\d,.]*|\d[\d,.]*\s?(?:USD|EUR|GBP|CNY|元)`)

func findPrices(text string) []string {
	matches := pricePattern.FindAllString(text, -1)
	seen := map[string]bool{}
	result := []string{}
	for _, match := range matches {
		match = strings.TrimSpace(match)
		if match != "" && !seen[match] {
			seen[match] = true
			result = append(result, match)
			if len(result) == 20 {
				break
			}
		}
	}
	return result
}

func firstPriceValue(prices []string) *float64 {
	if len(prices) == 0 {
		return nil
	}
	var builder strings.Builder
	for _, char := range prices[0] {
		if (char >= '0' && char <= '9') || char == '.' || char == ',' {
			builder.WriteRune(char)
		}
	}
	value, err := strconv.ParseFloat(strings.ReplaceAll(builder.String(), ",", ""), 64)
	if err != nil {
		return nil
	}
	return &value
}

func sendEmail(ctx context.Context, chat *AgentContext, tc ToolContext, args map[string]any) (any, error) {
	if len(splitAddresses(stringArg(args, "to"))) == 0 || strings.TrimSpace(stringArg(args, "subject")) == "" || strings.TrimSpace(stringArg(args, "text")) == "" {
		return map[string]any{"ok": false, "error": "邮件参数无效，请检查收件人、主题和正文。"}, nil
	}
	if tc.Mode != "run" {
		return map[string]any{"ok": false, "error": "发送邮件需要用户批准，请用 create_task 创建后台任务并提供完整的收件人、主题和正文。"}, nil
	}
	decision, err := WaitForApproval(ctx, chat, tc, ApprovalRequest{
		Tool: "SMTP_SEND_EMAIL", Action: "send", App: "SMTP 邮箱", Label: "发送消息",
		Title: "SMTP 邮箱：发送消息", Reason: "这封邮件将通过 SMTP 发送给最终收件人。",
		Args: args,
		Calls: []ApprovalCall{{
			Tool: "SMTP_SEND_EMAIL", App: "SMTP 邮箱", Label: "发送消息", Args: args,
		}},
	})
	if err != nil {
		return nil, err
	}
	if !decision.Approved {
		return map[string]any{"ok": false, "error": decision.Reason}, nil
	}
	return sendEmailApproved(ctx, decision.Args)
}

func sendEmailApproved(ctx context.Context, args map[string]any) (any, error) {
	to := splitAddresses(stringArg(args, "to"))
	cc := splitAddresses(stringArg(args, "cc"))
	bcc := splitAddresses(stringArg(args, "bcc"))
	subject := strings.TrimSpace(stringArg(args, "subject"))
	text := stringArg(args, "text")
	if len(to) == 0 || subject == "" || strings.TrimSpace(text) == "" {
		return map[string]any{"ok": false, "error": "邮件参数无效，请检查收件人、主题和正文。"}, nil
	}
	outbound := mail.To(mailAddresses(to)...)
	if len(cc) > 0 {
		outbound = outbound.CC(mailAddresses(cc)...)
	}
	if len(bcc) > 0 {
		outbound = outbound.BCC(mailAddresses(bcc)...)
	}
	if err := outbound.Send(ctx, mail.Message{Subject: subject, Text: text}); err != nil {
		return map[string]any{"ok": false, "error": err.Error()}, nil
	}
	return map[string]any{"ok": true, "accepted": to}, nil
}

func mailAddresses(addresses []string) []mail.Recipient {
	result := make([]mail.Recipient, 0, len(addresses))
	for _, address := range addresses {
		result = append(result, mail.Addr(address))
	}
	return result
}

func splitAddresses(raw string) []string {
	var result []string
	for _, item := range strings.Split(raw, ",") {
		if item = strings.TrimSpace(item); item != "" {
			result = append(result, item)
		}
	}
	return result
}
