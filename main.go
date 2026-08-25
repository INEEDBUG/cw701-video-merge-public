package main

import (
	"flag"
	"fmt"
	"log"
	"os"
	"time"
)

const version = "v2.0.0-cw701"

func main() {
	var cfg Config
	var interval time.Duration

	flag.StringVar(&cfg.Source, "source", "/input", "CW701 原始录像根目录（建议只读挂载）")
	flag.StringVar(&cfg.Output, "output", "/output", "合并录像输出目录")
	flag.StringVar(&cfg.StatePath, "state", "/state/state.json", "幂等状态文件")
	flag.StringVar(&cfg.Mode, "mode", "day", "合并粒度：day 或 hour")
	flag.DurationVar(&cfg.Settle, "settle", 30*time.Minute, "文件在多久未变化后才视为写入完成")
	flag.IntVar(&cfg.MaxGroups, "max-groups", 0, "单次最多处理的日期/小时组，0 为不限")
	flag.BoolVar(&cfg.DryRun, "dry-run", false, "只扫描和预览，不调用 FFmpeg")
	flag.StringVar(&cfg.FFmpeg, "ffmpeg", "ffmpeg", "FFmpeg 可执行文件")
	flag.StringVar(&cfg.FFprobe, "ffprobe", "ffprobe", "FFprobe 可执行文件")
	flag.DurationVar(&interval, "interval", 0, "常驻扫描间隔，例如 6h；0 表示运行一次后退出")
	showVersion := flag.Bool("version", false, "显示版本")
	flag.Parse()

	if *showVersion {
		fmt.Println(version)
		return
	}

	logger := log.New(os.Stdout, "", log.Ldate|log.Ltime|log.Lmicroseconds)
	cfg.Logger = logger

	for {
		if err := Run(cfg); err != nil {
			logger.Printf("运行失败: %v", err)
			if interval <= 0 {
				os.Exit(1)
			}
		}
		if interval <= 0 {
			return
		}
		logger.Printf("本轮结束，%s 后再次扫描", interval)
		time.Sleep(interval)
	}
}
