package publicweb

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"

	"go.laravel.com/httpclient"
)

func Client() *httpclient.Client {
	return httpclient.Accept("text/html,application/xhtml+xml,text/plain").
		UserAgent("Dotty/1.0 (+research bot)").
		Timeout(20 * time.Second).
		Transport(publicTransport()).
		CheckRedirect(func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return fmt.Errorf("重定向次数过多")
			}
			_, err := ValidateURL(req.Context(), req.URL.String())
			return err
		})
}

func ValidateURL(ctx context.Context, raw string) (*url.URL, error) {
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
