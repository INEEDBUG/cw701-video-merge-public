# CW701 Video Safety Merger

**把 CW701 摄像头的 MP4 短片按天或按小时合成一个文件，保留全部原片。** 适合在 Linux 或 NAS 上整理录像。Go 程序先找出写入已稳定的片段，再调用 FFmpeg 拼接，无需重新编码。

![同一时段的多个 MP4 录像片段按顺序合并为一个视频文件。](docs/images/overview.svg)

[分组预览](#先预览再合并) · [录制中的文件](#正在录制时的行为) · [Docker Compose](#docker-compose) · [下载 v2.0.0](https://github.com/INEEDBUG/cw701-video-merge-public/releases/tag/v2.0.0)

> 原始目录可以只读挂载。多台摄像机请分开指定输入、输出和状态文件，避免同一时段的画面混在一起。

## 一组录像如何变成一个文件

小时目录采用十位的 `YYYYMMDDHH` 命名。例如 `2026073010` 是 2026 年 7 月 30 日 10 点这一小时。

```text
example-input/
└── camera-id/
    └── 2026073010/
        ├── 10_segment-01.mp4
        └── 10_segment-02.mp4
```

这组片段满足稳定条件后，程序按完整路径排序并拼接，输出取决于所选模式。

| 模式 | 示例输出 |
| --- | --- |
| `day`（默认） | `example-output/2026/07/2026-07-30.mp4` |
| `hour` | `example-output/2026/07/30/10.mp4` |

程序按时间分组，同一输入根目录里的多台摄像机会被合并到同一时间组。如果要分别归档，每台摄像头使用独立的 `-source`、`-output` 和 `-state`。

## 先预览，再合并

下面按 CI 和 Docker 构建所用的 Go 1.24 演示。实际合并还需要 FFmpeg 和 FFprobe。先把少量已完成的 MP4 副本放进 [example-input/](example-input) 的示例目录结构，再从仓库根目录运行。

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

预览会在扫描期间使用状态目录里的临时锁文件，并列出可合并的组、片段数和输出路径。确认后去掉 `-dry-run` 才会调用 FFmpeg。默认只扫描一次，增加 `-interval 6h` 可每六小时扫描一次。

| 参数 | 用途 |
| --- | --- |
| `-source` | 原始录像根目录 |
| `-output` | 合并输出目录 |
| `-state` | 记录已完成任务的状态文件 |
| `-mode` | `day` 按天，`hour` 按小时 |
| `-settle` | 小时结束后和片段最后修改后都需经过的等待时间，默认 `30m` |
| `-max-groups` | 一轮处理的组数上限，`0` 为不限 |
| `-dry-run` | 预览分组和输出，跳过 FFmpeg |
| `-ffmpeg` / `-ffprobe` | 可执行文件路径，默认从 PATH 查找 `ffmpeg` 和 `ffprobe` |
| `-interval` | 常驻扫描间隔，`0` 为运行一次 |

## 正在录制时的行为

- 按天模式跳过当天及之后的录像，按小时模式跳过当前小时及之后的录像。若已进入扫描范围的文件仍在写入或大小为零，整天或整小时的对应组会推迟处理。
- FFmpeg 先写入 `.partial.mp4` 文件。FFprobe 确认文件大小和时长都大于零后，程序才原子改名为最终输出。
- 状态文件记录已完成组的指纹。重复运行会跳过指纹已记录且输出仍非空的任务，也会保留已有的非空输出文件。
- 原始片段不会被删除或覆盖。[扫描、合并与校验的实现](merger.go) · [分组与输出路径测试](merger_test.go)

## Docker Compose

[Compose 示例](compose.example.yml)关闭容器网络，使用只读根文件系统，禁止提权并移除全部 Linux capabilities。默认每六小时扫描一次。输入保持只读，输出和状态目录应由容器用户 `65534:65534` 写入。

```text
./example-input  -> /input   (只读)
./example-output -> /output  (读写)
./runtime/state  -> /state   (读写)
```

使用示例目录试跑。部署时在本地副本中调整挂载，生产录像路径留在自己的部署配置里。

```bash
docker compose -f compose.example.yml build
docker compose -f compose.example.yml up --abort-on-container-exit
```

## 来源与许可证

本项目是独立重写的 Go 实现，参考 [hslr-s/xiaomi-camera-merge](https://github.com/hslr-s/xiaomi-camera-merge) 的 FFmpeg concat 思路，并重新设计了只读输入、稳定性判断、排序、幂等状态、结果校验和容器隔离。公开版只收录源码、测试和通用容器示例，没有复制上游未声明许可证的源文件，也未包含录像、生产日志、NAS/SMB 路径、网络地址、UUID、凭据、私有镜像或本地部署资料。

本仓库当前未声明许可证。上游版权和许可证状态以其仓库为准。再分发或商用前，请先完成许可证审查并补充适用的许可证文件。

[项目归属](AUTHORS.md) · INEEDBUG 负责产品方向、关键决策与最终验收。

## 发布构建

使用 Go 1.24 或更高版本构建 Linux amd64 和 arm64 二进制并生成校验和。`dist/` 是 Git 忽略的本地产物目录。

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
