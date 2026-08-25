# CW701 Video Safety Merger

一个面向摄像头分片录像的安全合并器。它使用 Go 扫描按小时组织的 MP4 片段，并调用 FFmpeg 进行无损 concat 合并。输入目录可以只读挂载，原始片段不会被删除或覆盖。

本仓库是可公开分享的代码版本：不包含录像、生产日志、NAS/SMB 路径、网络地址、UUID、凭据、真实部署配置或私有容器镜像。

## 目录约定

扫描器识别以下通用结构：

```text
input/
└── camera-id/
    ├── YYYYMMDDHH/
    │   ├── 10_segment-01.mp4
    │   └── 10_segment-02.mp4
    └── ...
```

小时目录必须是 10 位的 `YYYYMMDDHH`。程序会按完整路径排序片段，并将已经稳定写入的小时目录按天或按小时合并。

## 安全行为

- 默认按天合并，也支持 `-mode hour` 按小时合并。
- 当前日期、当前小时和仍在写入的片段会被跳过。
- 原始目录只需要只读挂载；程序没有删除原片的功能。
- 输出先写入 `.partial.mp4`，通过 FFprobe 校验后再原子改名。
- 已完成任务使用指纹状态文件记录，重复运行不会重复生成。
- 已存在的非空输出不会被覆盖。
- Compose 示例关闭网络、使用只读根文件系统、禁止提权并移除全部 Linux capabilities。

## 本地运行

需要 Go 和 FFmpeg/FFprobe：

```bash
go test ./...
go build -trimpath -o cw701-video-merge .

./cw701-video-merge \
  -source ./example-input \
  -output ./example-output \
  -state ./runtime/state.json \
  -mode day \
  -settle 30m \
  -dry-run
```

去掉 `-dry-run` 才会调用 FFmpeg 生成输出。`-interval 6h` 可启用定时扫描；`-interval 0`（默认）表示运行一次后退出。

主要参数：

```text
-source       原始录像根目录
-output       合并输出目录
-state        幂等状态文件
-mode         day 或 hour
-settle       文件静默多久后才视为稳定，默认 30m
-max-groups   单次最多处理多少组，0 为不限
-dry-run      只预览，不调用 FFmpeg
-ffmpeg       FFmpeg 可执行文件，默认 ffmpeg
-ffprobe      FFprobe 可执行文件，默认 ffprobe
-interval     常驻扫描间隔，0 为运行一次
```

## Docker Compose 示例

复制 `compose.example.yml` 后按需要调整本地目录：

```bash
docker compose -f compose.example.yml build
docker compose -f compose.example.yml up --abort-on-container-exit
```

示例只使用仓库内的相对路径：

```text
./example-input  -> /input   (只读)
./example-output -> /output  (读写)
./runtime/state  -> /state   (读写)
```

运行前请确保输出和状态目录由容器用户 `65534:65534` 可写；不要把生产录像目录直接替换进公开配置文件。

## 输出结构

按天：

```text
output/YYYY/MM/YYYY-MM-DD.mp4
```

按小时：

```text
output/YYYY/MM/DD/HH.mp4
```

## 来源与改动范围

这是一个独立重写的 Go 实现，设计上参考了 [hslr-s/xiaomi-camera-merge](https://github.com/hslr-s/xiaomi-camera-merge) 的 FFmpeg concat 思路，并针对只读输入、稳定性判断、排序、幂等状态、输出校验和容器隔离重新设计。公开暂存版只发布本项目的 Go 实现、单元测试和通用容器示例，没有复制上游未声明许可证的源文件，也没有包含本地批处理脚本、截图或生产部署资料。

## 许可证说明

本仓库当前未声明许可证。上游项目的版权和许可证状态请以其仓库为准；若要再分发或用于商业项目，请先完成许可证审查并补充适用的许可证文件。

## 开发者与协作

- **INEEDBUG**：产品负责人、关键决策与最终验收。
- **OpenAI Codex**：AI 开发协作者。
- **Hermes Agent**：AI 开发协作者。

详细署名见 [AUTHORS.md](AUTHORS.md)。

## 发布构建

使用 Go 1.24 或更高版本生成 Linux amd64/arm64 可执行文件：

```bash
mkdir -p dist
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
  go build -trimpath -buildvcs=false -ldflags="-s -w" \
  -o dist/cw701-video-merge_v2.0.0_linux_amd64 .
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 \
  go build -trimpath -buildvcs=false -ldflags="-s -w" \
  -o dist/cw701-video-merge_v2.0.0_linux_arm64 .
sha256sum dist/cw701-video-merge_v2.0.0_linux_* > dist/SHA256SUMS
```

本地发布产物放在 `dist/`，该目录默认被 Git 忽略；公开仓库只提交源码和构建说明，不提交二进制。
