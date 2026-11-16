package proxycore

import (
	"fmt"
	"strings"
)

// renderConfig builds a mihomo config.yaml from the enabled subscriptions.
//
// Each subscription becomes an http proxy-provider (mihomo parses the share-link
// / base64 / clash formats itself and auto-refreshes on `interval` — that is the
// "auto-pull latest"). AUTO is a url-test group over every provider (fastest live
// node wins, with its own health-check = "测活"). SELECT defaults to AUTO but can
// be pinned to a specific node by the WAF-rotation path. All traffic matches to
// SELECT.
//
// The config is written by VERTEX, not hand-edited, so values are escaped
// conservatively (URLs quoted). Ports bind to 127.0.0.1 only.
func renderConfig(subs []Subscription, set Settings, secret string) string {
	set = set.withDefaults()
	var b strings.Builder
	fmt.Fprintf(&b, "mixed-port: %d\n", set.MixedPort)
	b.WriteString("allow-lan: false\n")
	b.WriteString("bind-address: 127.0.0.1\n")
	b.WriteString("mode: rule\n")
	b.WriteString("log-level: warning\n")
	b.WriteString("ipv6: false\n")
	b.WriteString("unified-delay: true\n")
	fmt.Fprintf(&b, "external-controller: 127.0.0.1:%d\n", set.CtlPort)
	fmt.Fprintf(&b, "secret: %q\n", secret)
	b.WriteString("profile:\n  store-selected: false\n  store-fake-ip: false\n")

	b.WriteString("proxy-providers:\n")
	for i, s := range subs {
		name := fmt.Sprintf("sub%d", i)
		fmt.Fprintf(&b, "  %s:\n", name)
		b.WriteString("    type: http\n")
		fmt.Fprintf(&b, "    url: %q\n", s.URL)
		fmt.Fprintf(&b, "    interval: %d\n", set.PullIntervalS)
		fmt.Fprintf(&b, "    path: ./providers/%s.yaml\n", name)
		b.WriteString("    health-check:\n")
		b.WriteString("      enable: true\n")
		fmt.Fprintf(&b, "      url: %s\n", set.TestURL)
		fmt.Fprintf(&b, "      interval: %d\n", set.HealthIntervalS)
	}

	b.WriteString("proxy-groups:\n")
	// AUTO: fastest live node across all providers.
	b.WriteString("  - name: AUTO\n")
	b.WriteString("    type: url-test\n")
	b.WriteString("    use:\n")
	for i := range subs {
		fmt.Fprintf(&b, "      - sub%d\n", i)
	}
	fmt.Fprintf(&b, "    url: %s\n", set.TestURL)
	fmt.Fprintf(&b, "    interval: %d\n", set.HealthIntervalS)
	b.WriteString("    tolerance: 80\n")
	// SELECT: default AUTO; the rotation path pins it to a specific node on a block.
	b.WriteString("  - name: SELECT\n")
	b.WriteString("    type: select\n")
	b.WriteString("    proxies:\n")
	b.WriteString("      - AUTO\n")
	b.WriteString("      - DIRECT\n")
	b.WriteString("    use:\n")
	for i := range subs {
		fmt.Fprintf(&b, "      - sub%d\n", i)
	}

	b.WriteString("rules:\n")
	b.WriteString("  - MATCH,SELECT\n")
	return b.String()
}
