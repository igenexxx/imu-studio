package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"imu-studio/internal/runner"
)

func main() {
	var opts runner.Options
	flag.BoolVar(&opts.SimMode, "sim", false, "Run with deterministic synthetic 9-DoF IMU simulator")
	flag.StringVar(&opts.SimScene, "scene", "", "Initial simulator scene (quiet_desk|fan_imbalance|printer_resonance|hidden_magnet|tamper_pickup|car_gforce)")
	flag.BoolVar(&opts.MCPMode, "mcp", false, "Run JSON-RPC 2.0 stdio MCP server (must be enabled in Settings)")
	flag.BoolVar(&opts.ProbeMode, "probe", false, "Probe BMI270/BMM150/M5IOE1 sensors, live telemetry, 3-model .czml suite, and exit")
	flag.StringVar(&opts.FBPath, "fb", "", "Framebuffer device path (default /dev/fb0)")
	flag.StringVar(&opts.ConfigPath, "config", "", "Override config.json path")
	flag.Parse()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := runner.Run(ctx, opts); err != nil {
		fmt.Fprintf(os.Stderr, "%v\n", err)
		os.Exit(1)
	}
}
