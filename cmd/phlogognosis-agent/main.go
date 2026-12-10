// Command phlogognosis-agent runs a Mihomo selection agent: it measures a
// dedicated measurement group and applies Phlogo's recommendation to a live
// Selector group, replacing that group's native url-test/fallback choice.
package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/takomitkm/PhlogoGnosis/adapters/mihomo"
	xrayadapter "github.com/takomitkm/PhlogoGnosis/adapters/xray"
	"github.com/takomitkm/PhlogoGnosis/internal/agentapi"
	"github.com/takomitkm/PhlogoGnosis/observability"
	"github.com/takomitkm/PhlogoGnosis/selection"
)

var toolVersion = "dev"

func main() {
	var (
		configPath  = flag.String("config", "", "agent JSON config")
		xrayMode    = flag.Bool("xray", false, "run the Xray agent with -config")
		once        = flag.Bool("once", false, "run one measure/recommend/apply cycle and exit")
		deriveSrc   = flag.String("derive-config", "", "real Mihomo YAML to derive an agent-ready config from")
		derivedOut  = flag.String("derived", "", "derived Mihomo config output")
		deriveSB    = flag.String("derive-singbox", "", "converter output JSON to derive a sing-box agent config from")
		sbOut       = flag.String("singbox-config", "", "derived sing-box config output")
		livePort    = flag.Int("live-port", 17897, "derived live SOCKS port")
		coreLabel   = flag.String("core-label", "sing-box", "core label recorded in the agent config")
		deriveXray  = flag.String("derive-xray", "", "Sub-Store v2ray output to derive an Xray agent config from")
		xrayConfig  = flag.String("xray-config", "", "derived Xray config output")
		xrayMap     = flag.String("xray-map", "", "derived Xray static map output")
		xrayBinary  = flag.String("xray-binary", "xray", "Xray binary path for the agent config")
		balancer    = flag.String("balancer", "phlogo-live", "Xray balancer tag to override")
		measureBase = flag.Int("measure-base-port", 22001, "first Xray measurement SOCKS port")
		nodes       = flag.Int("nodes", 6, "maximum leaf nodes to select/measure (0 = all)")
		exclude     = flag.String("exclude", "剩余流量|套餐到期|距离下次", "node-name exclude regexp")
		agentOut    = flag.String("agent-config-out", "", "write a matching agent JSON config")
		liveGroup   = flag.String("live-group", "", "live Selector group to manage")
		measureGrp  = flag.String("measure-group", "__phlogo_measure", "dedicated measurement Selector group")
		mixedPort   = flag.Int("mixed-port", 17897, "derived instance mixed port")
		measurePort = flag.Int("measure-port", 17898, "derived measurement SOCKS port")
		apiPort     = flag.Int("api-port", 19097, "derived controller port")
		secret      = flag.String("secret", "", "derived controller secret (random when empty)")
		manage      = flag.Bool("manage", true, "apply recommendations to the live group")
		statusOut   = flag.String("status-out", "", "write the post-step status (including live_now) to this JSON file")
		showVersion = flag.Bool("version", false, "print version and exit")
	)
	flag.Parse()
	if *showVersion {
		fmt.Println(toolVersion)
		return
	}
	if *deriveSB != "" {
		if *sbOut == "" {
			fmt.Fprintln(os.Stderr, "agent: -singbox-config is required with -derive-singbox")
			os.Exit(2)
		}
		if *liveGroup == "" {
			*liveGroup = "phlogo-live"
		}
		if *measureGrp == "__phlogo_measure" {
			*measureGrp = "phlogo-measure"
		}
		if *secret == "" {
			*secret = randomSecret()
		}
		selected, err := deriveSingboxAgent(*deriveSB, *sbOut, *liveGroup, *measureGrp, *livePort, *measurePort, *apiPort, *secret, *nodes, *exclude)
		if err != nil {
			fmt.Fprintln(os.Stderr, "agent:", err)
			os.Exit(1)
		}
		if *agentOut != "" {
			cfg := mihomo.DefaultConfig()
			cfg.Controller = fmt.Sprintf("http://127.0.0.1:%d", *apiPort)
			cfg.Secret = *secret
			cfg.LiveGroup = *liveGroup
			cfg.MeasureGroup = *measureGrp
			cfg.MeasureSocks = fmt.Sprintf("127.0.0.1:%d", *measurePort)
			cfg.Manage = *manage
			cfg.Nodes = selected
			cfg.Listen = "127.0.0.1:18080"
			cfg.Token = randomSecret()
			raw, _ := json.MarshalIndent(cfg, "", "  ")
			if err := os.WriteFile(*agentOut, append(raw, '\n'), 0o600); err != nil {
				fmt.Fprintln(os.Stderr, "agent:", err)
				os.Exit(1)
			}
			fmt.Printf("agent config: %s\n", *agentOut)
		}
		fmt.Printf("sing-box config: %s\ncore: %s\nlive_group: %s\nmeasure_group: %s\ncontroller: 127.0.0.1:%d\nselected_nodes: %d\n", *sbOut, *coreLabel, *liveGroup, *measureGrp, *apiPort, selected)
		return
	}
	if *deriveXray != "" {
		if *xrayConfig == "" || *xrayMap == "" {
			fmt.Fprintln(os.Stderr, "agent: -xray-config and -xray-map are required with -derive-xray")
			os.Exit(2)
		}
		if *liveGroup == "" {
			*liveGroup = *balancer
		}
		nodes, err := xrayadapter.Derive(*deriveXray, *xrayConfig, *xrayMap, *balancer, *coreLabel, *livePort, *measureBase, *apiPort, *nodes, *exclude)
		if err != nil {
			fmt.Fprintln(os.Stderr, "agent:", err)
			os.Exit(1)
		}
		if *agentOut != "" {
			cfg := xrayadapter.DefaultConfig()
			cfg.XrayBinary = *xrayBinary
			cfg.APIServer = fmt.Sprintf("127.0.0.1:%d", *apiPort)
			cfg.Balancer = *balancer
			cfg.MapPath = *xrayMap
			cfg.LiveSocks = fmt.Sprintf("127.0.0.1:%d", *livePort)
			cfg.Manage = *manage
			raw, _ := json.MarshalIndent(cfg, "", "  ")
			if err := os.WriteFile(*agentOut, append(raw, '\n'), 0o600); err != nil {
				fmt.Fprintln(os.Stderr, "agent:", err)
				os.Exit(1)
			}
			fmt.Printf("agent config: %s\n", *agentOut)
		}
		fmt.Printf("xray config: %s\nmap: %s\nbalancer: %s\napi: 127.0.0.1:%d\nnodes: %d\n", *xrayConfig, *xrayMap, *balancer, *apiPort, len(nodes))
		return
	}
	if *deriveSrc != "" {
		if *derivedOut == "" {
			fmt.Fprintln(os.Stderr, "agent: -derived is required with -derive-config")
			os.Exit(2)
		}
		if *liveGroup == "" {
			fmt.Fprintln(os.Stderr, "agent: -live-group is required with -derive-config")
			os.Exit(2)
		}
		if *secret == "" {
			*secret = randomSecret()
		}
		if err := mihomo.DeriveConfig(*deriveSrc, *derivedOut, mihomo.DeriveOptions{
			MixedPort: *mixedPort, APIPort: *apiPort, MeasurePort: *measurePort,
			LiveGroup: *liveGroup, MeasureGroup: *measureGrp, Secret: *secret,
		}); err != nil {
			fmt.Fprintln(os.Stderr, "agent:", err)
			os.Exit(1)
		}
		if *agentOut != "" {
			cfg := mihomo.DefaultConfig()
			cfg.Controller = fmt.Sprintf("http://127.0.0.1:%d", *apiPort)
			cfg.Secret = *secret
			cfg.LiveGroup = *liveGroup
			cfg.MeasureGroup = *measureGrp
			cfg.MeasureSocks = fmt.Sprintf("127.0.0.1:%d", *measurePort)
			cfg.Manage = *manage
			cfg.Listen = "127.0.0.1:18080"
			cfg.Token = randomSecret()
			raw, _ := json.MarshalIndent(cfg, "", "  ")
			if err := os.WriteFile(*agentOut, append(raw, '\n'), 0o600); err != nil {
				fmt.Fprintln(os.Stderr, "agent:", err)
				os.Exit(1)
			}
			fmt.Printf("agent config: %s\n", *agentOut)
		}
		fmt.Printf("derived: %s\nlive_group: %s\nmeasure_group: %s\ncontroller: 127.0.0.1:%d\n", *derivedOut, *liveGroup, *measureGrp, *apiPort)
		return
	}
	if *configPath == "" {
		fmt.Fprintln(os.Stderr, "usage: phlogognosis-agent -config agent.json [-once] | -derive-config real.yaml -live-group <group> -derived out.yaml")
		flag.PrintDefaults()
		os.Exit(2)
	}
	if *xrayMode {
		cfg, err := xrayadapter.Load(*configPath)
		if err != nil {
			fmt.Fprintln(os.Stderr, "agent:", err)
			os.Exit(1)
		}
		observability.Init("phlogognosis-agent")
		agent, err := xrayadapter.New(cfg)
		if err != nil {
			fmt.Fprintln(os.Stderr, "agent:", err)
			os.Exit(1)
		}
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		if *once {
			oneCtx, cancel := context.WithTimeout(ctx, 15*time.Minute)
			defer cancel()
			rec, err := agent.Step(oneCtx)
			if err != nil {
				fmt.Fprintln(os.Stderr, "agent:", err)
				os.Exit(1)
			}
			printRecommendation(rec)
			st := agent.Status()
			fmt.Printf("status: applied=%v selected=%q live_exit=%q\n", st.Applied, st.SelectedTag, st.LiveExit)
			if *statusOut != "" {
				payload := map[string]any{"selected": st.SelectedLabel, "tag": st.SelectedTag, "applied": st.Applied, "live_exit": st.LiveExit, "live_error": st.LiveError}
				raw, _ := json.MarshalIndent(payload, "", "  ")
				if err := os.WriteFile(*statusOut, append(raw, '\n'), 0o600); err != nil {
					fmt.Fprintln(os.Stderr, "agent:", err)
					os.Exit(1)
				}
			}
			return
		}
		if cfg.Listen != "" {
			server, err := agentapi.NewServer(agent, cfg.Listen, cfg.Token)
			if err != nil {
				fmt.Fprintln(os.Stderr, "agent:", err)
				os.Exit(1)
			}
			go func() {
				if err := server.Start(ctx); err != nil {
					fmt.Fprintln(os.Stderr, "agent api:", err)
				}
			}()
			fmt.Printf("local api: http://%s/v1/health\n", cfg.Listen)
		}
		if err := agent.Run(ctx); err != nil && ctx.Err() == nil {
			fmt.Fprintln(os.Stderr, "agent:", err)
			os.Exit(1)
		}
		return
	}
	cfg, err := mihomo.Load(*configPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, "agent:", err)
		os.Exit(1)
	}
	observability.Init("phlogognosis-agent")
	agent, err := mihomo.New(cfg)
	if err != nil {
		fmt.Fprintln(os.Stderr, "agent:", err)
		os.Exit(1)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if *once {
		oneCtx, cancel := context.WithTimeout(ctx, 15*time.Minute)
		defer cancel()
		rec, err := agent.Step(oneCtx)
		if err != nil {
			fmt.Fprintln(os.Stderr, "agent:", err)
			os.Exit(1)
		}
		printRecommendation(rec)
		live, liveErr := agent.LiveSelection(oneCtx)
		fmt.Printf("status: applied=%v selected=%q live_now=%q\n", agent.Status().Applied, agent.Status().SelectedNode, live)
		if *statusOut != "" {
			payload := map[string]any{
				"selected": agent.Status().SelectedNode, "applied": agent.Status().Applied,
				"live_now": live, "live_error": errorString(liveErr),
			}
			raw, _ := json.MarshalIndent(payload, "", "  ")
			if err := os.WriteFile(*statusOut, append(raw, '\n'), 0o600); err != nil {
				fmt.Fprintln(os.Stderr, "agent:", err)
				os.Exit(1)
			}
			fmt.Printf("status file: %s\n", *statusOut)
		}
		return
	}
	if cfg.Listen != "" {
		server, err := mihomo.NewServer(agent, cfg.Listen, cfg.Token)
		if err != nil {
			fmt.Fprintln(os.Stderr, "agent:", err)
			os.Exit(1)
		}
		go func() {
			if err := server.Start(ctx); err != nil {
				fmt.Fprintln(os.Stderr, "agent api:", err)
			}
		}()
		fmt.Printf("local api: http://%s/v1/health\n", cfg.Listen)
	}
	if err := agent.Run(ctx); err != nil && ctx.Err() == nil {
		fmt.Fprintln(os.Stderr, "agent:", err)
		os.Exit(1)
	}
}

func printRecommendation(rec selection.Recommendation) {
	if rec.Selected == nil {
		fmt.Printf("selected: none (%s)\n", rec.Reason)
		return
	}
	fmt.Printf("selected: %s (%s)\nreason: %s\nconfidence: %.2f\n", rec.Selected.Path.DisplayName, rec.Selected.Path.ID, rec.Reason, rec.Confidence)
}

func errorString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func randomSecret() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("phlogognosis-%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(b[:])
}
