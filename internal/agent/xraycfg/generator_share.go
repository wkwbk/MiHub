package xraycfg

import (
	"encoding/base64"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"github.com/wkwbk/MiHub/internal/agent/protocol"
	"github.com/wkwbk/MiHub/internal/agent/shareuri"
)

// BuildClientShareLink generates a client URI for a specific client inside an inbound.
func BuildClientShareLink(ib protocol.InboundSpec, client protocol.ClientSpec, publicHost string) string {
	host, port, hostPort := shareuri.ResolveEndpoint(ib.ShareHost, ib.SharePort, publicHost, ib.Port)

	remark := strings.TrimSpace(client.Email)
	if remark == "" {
		remark = strings.TrimSpace(ib.Remark)
	}
	if remark == "" {
		remark = ib.Tag
	}

	proto := strings.ToLower(strings.TrimSpace(ib.Protocol))
	netType := strings.ToLower(strings.TrimSpace(ib.StreamSettings.Network))
	if netType == "" {
		netType = "tcp"
	}
	sec := strings.ToLower(strings.TrimSpace(ib.StreamSettings.Security))
	if sec == "" {
		sec = "none"
	}

	switch proto {
	case "vless":
		enc := strings.TrimSpace(ib.Encryption)
		if enc == "" {
			enc = "none"
		}
		flow := ""
		if client.Flow != "" && netType == "tcp" && (sec == "reality" || sec == "tls") {
			flow = client.Flow
		}
		return shareuri.BuildVLESS(client.UUID, hostPort, remark, enc, flow, ib.StreamSettings, shareuri.SecurityQueryOptions{
			DefaultRealityFP:     "chrome",
			IncludeAllowInsecure: true,
		})

	case "trojan":
		return shareuri.BuildTrojan(client.Password, hostPort, remark, ib.StreamSettings, shareuri.SecurityQueryOptions{
			DefaultRealityFP:     "chrome",
			IncludeAllowInsecure: true,
		})

	case "hysteria":
		return shareuri.BuildHysteria2(client.Password, host, hostPort, remark, ib.StreamSettings, ib.Hysteria2Settings)

	case "vmess":
		return shareuri.BuildVMess(host, port, client.UUID, remark, ib.StreamSettings)

	case "shadowsocks":
		method := strings.TrimSpace(ib.Method)
		if method == "" {
			method = "2022-blake3-aes-128-gcm"
		}
		credPass := strings.TrimSpace(client.Password)
		if IsSS2022Method(method) && strings.TrimSpace(ib.Password) != "" && credPass != "" {
			credPass = strings.TrimSpace(ib.Password) + ":" + credPass
		} else if credPass == "" {
			credPass = strings.TrimSpace(ib.Password)
		}
		userInfo := base64.RawURLEncoding.EncodeToString([]byte(method + ":" + credPass))
		return fmt.Sprintf("ss://%s@%s#%s", userInfo, hostPort, url.PathEscape(remark))

	default:
		return ""
	}
}

// BuildStandaloneShareLink generates a convenience URI for clientless inbounds (mixed/http/wireguard).
func BuildStandaloneShareLink(ib protocol.InboundSpec, publicHost string) string {
	_, _, hostPort := shareuri.ResolveEndpoint(ib.ShareHost, ib.SharePort, publicHost, ib.Port)
	remark := strings.TrimSpace(ib.Remark)
	if remark == "" {
		remark = ib.Tag
	}
	switch strings.ToLower(strings.TrimSpace(ib.Protocol)) {
	case "mixed":
		if ib.MixedSettings != nil && ib.MixedSettings.Auth == "password" && len(ib.MixedSettings.Accounts) > 0 {
			acc := ib.MixedSettings.Accounts[0]
			cred := base64.StdEncoding.EncodeToString([]byte(acc.User + ":" + acc.Pass))
			return fmt.Sprintf("socks://%s@%s#%s", cred, hostPort, url.PathEscape(remark))
		}
		return fmt.Sprintf("socks://%s#%s", hostPort, url.PathEscape(remark))
	case "http":
		if ib.HTTPSettings != nil && len(ib.HTTPSettings.Accounts) > 0 {
			acc := ib.HTTPSettings.Accounts[0]
			return fmt.Sprintf("http://%s:%s@%s#%s", url.QueryEscape(acc.User), url.QueryEscape(acc.Pass), hostPort, url.PathEscape(remark))
		}
		return fmt.Sprintf("http://%s#%s", hostPort, url.PathEscape(remark))
	case "wireguard":
		if ib.WireguardSettings != nil && len(ib.WireguardSettings.Peers) > 0 {
			peer := ib.WireguardSettings.Peers[0]
			if strings.TrimSpace(peer.PrivateKey) != "" && strings.TrimSpace(ib.WireguardSettings.PublicKey) != "" {
				q := url.Values{}
				q.Set("publickey", ib.WireguardSettings.PublicKey)
				if len(peer.AllowedIPs) > 0 {
					q.Set("address", strings.Join(peer.AllowedIPs, ","))
				}
				if ib.WireguardSettings.MTU > 0 {
					q.Set("mtu", strconv.Itoa(ib.WireguardSettings.MTU))
				}
				return fmt.Sprintf("wireguard://%s@%s?%s#%s",
					url.PathEscape(peer.PrivateKey), hostPort, q.Encode(), url.PathEscape(remark))
			}
		}
	}
	return ""
}
