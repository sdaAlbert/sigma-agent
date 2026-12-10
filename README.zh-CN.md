<p align="center">
  <img src="docs/assets/sigma-agent-mark.svg" alt="Sigma Agent 标志" width="112">
</p>

<h1 align="center">Sigma Agent</h1>

[![CI](https://github.com/sdaAlbert/sigma-agent/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/sdaAlbert/sigma-agent/actions/workflows/ci.yml)

<p align="center">
  <a href="README.md">English</a> · <a href="README.zh-CN.md">简体中文</a>
</p>

Sigma 是一个用 Go 编写的 Coding Agent，面向真实仓库里的代码任务。它连接模型与项目工具，支持从代码调查、实现修改到验证的完整工作流。

## 开始使用

需要一个受支持模型提供商的 API Key。Sigma 默认在主机上执行命令，不要求 Docker；将 `command_execution_mode` 设为 `docker` 后，项目命令才会放入 Linux 容器执行。Git 是可选的，可提供本地 Git 操作和 diff 检查。从当前源码构建需要 Go 1.26+。

在 `go-runtime` 目录构建并安装 `sigma`：

```powershell
$binDir = Join-Path (go env GOPATH) 'bin'
go build -o (Join-Path $binDir 'sigma.exe') ./cmd/sigma-agent
sigma --version
```

或构建 Windows 可执行文件：

```powershell
go build -o sigma.exe ./cmd/sigma-agent
```

进入要处理的仓库启动 Sigma：

```powershell
cd C:\work\target-repository
sigma
```

TUI 会自动启动会话。输入 `/login` 保存提供商 Key，输入 `/model` 选择模型，然后直接输入任务。脚本模式也可以通过环境变量提供模型 Key。交互细节见[使用指南](docs/USAGE.md)；提供商、凭据和运行时设置见[配置说明](docs/CONFIGURATION.md)。

## 实验成果与产品亮点

**评测成果：** [SWE-bench Verified Mini 公开榜单](https://hal.cs.princeton.edu/swebench_verified_mini)截至 2026-11-05 的历史最高成绩为 **54%**，由 SWE-Agent 搭配 o4-mini Low、Claude 3.7 Sonnet High 和 Claude Opus 4.1 High 的公开运行并列取得。Sigma 在固定 50 题上的混合模型实验，DeepSeek thinking 开启前为 **34/50（68%）**，引入 DeepSeek Flash thinking 后当前累计为 **40/50（80%）**。运行使用过 MiniMax M3/M3.1 Flash 和 DeepSeek Flash。查看[结果与逐题证据](evals/swebench-verified-mini/evaluation-results.md)。

**公开成绩参照：** 官方 500 题 [SWE-bench Verified 榜单](https://www.swebench.com/)的全 Agent 列表最高条目为 79.2%（Claude 4.5 Opus，Sonar Foundation Agent / live-SWE-agent 两个提交）；统一 Harness 的 Bash-only 列表最高为 76.8%（Claude 4.5 Opus high + mini-SWE-agent 2.0.0）。DeepSeek 的 [V4 模型卡](https://huggingface.co/deepseek-ai/DeepSeek-V4-Flash)列出 Flash/Pro 在 Non-Think/High/Max 六种设置下的 Verified 成绩；六项简单平均为 **77.5%**（此处计算，不是厂商公布的汇总分），其中 V4-Pro Max 为 80.6%，V4-Flash Think-Max 为 79.0%。DeepSeek 表示其代码 Agent 评测使用 [DeepSeek Harness minimal mode](https://api-docs.deepseek.com/updates/)、max effort、`top_p=0.95` 和 `temperature=1.0`。这些 500 题结果使用的模型、Harness 和评测条件不同，只作背景参照，不能与我们的 Mini 50 直接比较。


各次运行按记录的配置启用 Skills 和 Memory；没有把官方补丁、隐藏测试或标准答案预置进去。Skill 写的是可复用的通用工作方法，快照可在 [reference 目录](evals/swebench-verified-mini/reference/README.md)查看。Memory 会随运行累积，不同题目的记忆状态可能不同，具体条件见逐题记录。

- **面向真实 Issue 的编码流程：** 在持久化会话中浏览仓库、修改代码、运行项目命令和测试，并检查最终 diff。
- **贴合仓库的执行环境：** Agent 可检查项目配置并准备可复用 Docker 工具链；仓库命令在有资源限制的容器中运行。
- **支持长任务：** 会话保存对话、流式草稿和工具操作恢复状态，并支持恢复；每个 session 的进程租约避免两个 Sigma 进程同时续写同一段对话。基于 Git 的代码检查点支持预览和恢复。
- **可扩展：** Sigma 支持包内 Skills、单独配置的 MCP 服务、JavaScript 工作流扩展和命令行工具；JS 与命令工具共用工具目录、检索和权限执行路径。记忆检索仍属实验能力，尚无隔离实验能证明它提高了修复成功率。
- **Go 原生 Agent Runtime：** 模型流式调用、工具生命周期、权限策略、上下文管理和工作区工具均由 Go 实现。

## Sigma 与 Pi 的关系

Sigma 从 [Pi](https://github.com/earendil-works/pi) 的 Agent Loop、工具生命周期和持久化会话设计中获得启发。两者定位和成熟度不同。

| 方面 | Pi | Sigma |
| --- | --- | --- |
| 主要目标 | 极简、可定制的 Coding Agent Harness | 面向仓库任务和后端集成的 Go 原生 Runtime |
| 运行时 | TypeScript / Node.js | Go 可执行程序；默认在主机执行命令，也可选 Docker |
| 交互方式 | 交互式 CLI、print/JSON、RPC 和 TypeScript SDK | 集成终端 TUI、单次 `--task`/JSONL 和本机 `--serve` 任务 API |
| 扩展方式 | Extensions、Skills、提示词模板、主题和可分发的包；自定义机制与交互模式见 [Coding Agent README](https://github.com/earendil-works/pi/blob/main/packages/coding-agent/README.md) | 包内 Skills、单独配置的 MCP 服务、JavaScript 工作流扩展和命令行工具；JS 与命令工具共用工具宿主及注册表 |
| 执行隔离 | 默认工具与 Pi 进程使用相同权限；官方文档另行介绍可选容器/虚拟机隔离 | 文件工具直接修改所选仓库；命令默认使用 Sigma 进程权限在主机执行，也可选 Docker 隔离 |
| 环境准备 | 使用本机工具链，或另行配置容器/沙箱 | 默认使用主机已安装的工具；Docker 模式下 Agent 可检查项目配置并准备缓存镜像 |
| 编码任务重点与证据 | Pi 是更广泛、成熟且可定制的 Coding Agent Harness，支持多种交互方式和扩展生态 | Sigma 专注仓库 Issue 修复，提供仓库感知的 Docker 环境准备和由 Runtime 管控的测试/diff 验证；Mini 实验的范围和证据边界见下文 |

### Runtime 执行流程

```text
用户任务 / steering 指令
        ↓
持久化会话 transcript
        ↓
流式模型适配器 → assistant 文本与工具调用事件
        ↓
工具参数校验与权限策略
        ↓
有界执行：独立只读操作可并行；写入和命令按序执行
        ↓
工具结果追加到会话 → 下一轮模型调用
```

当前模型边界支持 Anthropic Messages 和兼容 OpenAI Chat Completions 的 API；内置 MiniMax、Anthropic、OpenAI、DeepSeek 和 OpenRouter 提供商。运行时配置可调整轮数/工具预算、上下文压缩、模型和工具超时、重试与工具权限，详见[配置说明](docs/CONFIGURATION.md)。

## Docker 命令隔离与环境准备

默认情况下，Sigma 的 `run_command` 在主机上执行：Windows 使用 PowerShell，macOS/Linux 使用 Bash（不可用时退回 `sh`），命令继承当前用户的权限、环境、文件和网络访问能力。将 `command_execution_mode` 设为 `docker`，或启动时传 `--command-execution-mode docker`，即可改用 Docker。Docker 模式以可写方式挂载工作区到 `/workspace`，移除 Linux capabilities、启用 `no-new-privileges`，并限制为 2 GiB 内存、2 个 CPU、128 个进程和 5 分钟运行时间。容器网络默认关闭；可用 `/settings`、`allow_container_network` 或 `--allow-container-network` 开启。该网络设置仅适用于 Docker 模式。包缓存保存在所选工作区中，可供后续命令复用。

运行命令前，Agent 可以检查仓库 Dockerfile、devcontainer、CI workflow、README 和依赖清单，再调用 `prepare_environment` 指定基础镜像与准备命令。Sigma 会构建并缓存派生镜像，供后续命令和恢复的 session 复用。Docker 构建上下文只有自动生成的 Dockerfile，不包含仓库源码；需要下载系统包或项目依赖时，应有意识地开启网络。

Docker 是可选的**命令执行隔离层**，不等于整个 Agent 都处在完整安全沙箱中。模型客户端和仓库文件工具仍由 Sigma 进程运行。Docker 模式把所选仓库以读写方式挂载进容器，其他主机目录不会挂入；host 模式的 shell 命令则继承当前用户的主机权限。默认情况下两种模式都操作所选目录；使用 `--isolated` 时，操作对象改为单独的 Git worktree。容器不是面向恶意多租户任务的强化安全边界。

镜像复用、网络行为、资源限制和清理方式见[Docker 文档](docs/DOCKER.md)与[配置说明](docs/CONFIGURATION.md)。

## 项目结构与设计

Go 可执行程序由 `cmd/sigma-agent` 负责组装，可复用的实现模块放在 `internal/`。CLI 是最外层的组装入口，可以依赖内部模块；内部模块不能反向依赖 CLI。

| 路径 | 职责 |
| --- | --- |
| `cmd/sigma-agent` | `sigma` 可执行程序：命令行参数、进程生命周期、运行时组装、setup、TUI、包管理命令和工作流扩展宿主。`main.go` 负责组装，`tui.go` 负责 Bubble Tea 界面。 |
| `internal/agent` | 通用对话运行时：会话与 transcript、流式模型适配器、工具调度和策略、上下文管理、故障恢复及会话存储。 |
| `internal/workspace` | Sigma 的编码工作区：文件读写/搜索工具、Docker 命令和环境准备、项目指引、Skills、记忆及工作区 diff。它依赖 `agent` 的接口，`agent` 不依赖它。 |
| `internal/model` | Provider/模型列表、模型选择配置、凭据查询和模型构造。 |
| `internal/config` | 运行时配置结构、默认值、加载和校验。 |
| `internal/credentials` | 模型与 GitHub 集成使用的本地凭据存储。 |
| `internal/fsx` | 跨操作系统的小型文件系统原语，例如原子替换。 |
| `internal/mcp` | MCP stdio 与 Streamable HTTP 客户端及服务进程生命周期管理。 |
| `internal/mcpconfig` | MCP 配置加载，并将配置的服务器转换为运行时工具。 |
| `internal/pkgmgr` | 包来源解析、包安装和本地包注册表。 |
| `internal/server` | 后端任务服务实现。 |
| `internal/workflow` | 工作流扩展接口与分发：命令、工具、确认、通知和生命周期事件。 |

`agent` 负责模型对话和工具生命周期；`workspace` 提供面向项目的编码工具。`model` 选择并构造 Provider 适配器，协议实现位于 `agent`。完整组件关系与依赖边界见[架构说明](docs/ARCHITECTURE.md)、[配置说明](docs/CONFIGURATION.md)和[Agent 设计说明](docs/AGENT_DESIGN_NOTES.md)。

## 评测

在一次递归自改进（RSI）试点中，RSI 生成的 Sigma 候选版本解出了此前未通过的 Sphinx #8035。SWE-bench 官方评测通过了目标测试（F2P 1/1）和两项回归测试（P2P 2/2）。当时的候选验证曾误报，需要人工恢复。[试点记录与官方报告](evals/planned/rsi-pilot-20261123-results.zh-CN.md) · [RSI 使用说明](docs/SELF_IMPROVEMENT.md)

[`evals/`](evals/README.md) 收录 50 题结果表与失败分析、实验方法、评测协议、问题与恢复记录，以及逐题详情。建议先读[结果与失败分析](evals/swebench-verified-mini/evaluation-results.md)，再读[实验方法](evals/swebench-verified-mini/experiment-method.md)；复现实验或排查运行问题时，再查[评测协议](evals/swebench-verified-mini/benchmark-protocol.md)和[问题日志](evals/swebench-verified-mini/evaluation-issues.md)。

了解项目本身可先读[架构说明](docs/ARCHITECTURE.md)，其中介绍组件边界和 Runtime 流程；[Agent 设计说明](docs/AGENT_DESIGN_NOTES.md)与[写代码能力迭代记录](docs/SIGMA_CODING_AGENT_ITERATION_HISTORY.md)记录编码行为设计及其演进；[配置说明](docs/CONFIGURATION.md)、[使用指南](docs/USAGE.md)和[Docker 文档](docs/DOCKER.md)介绍配置与操作。

## 扩展能力

Sigma 的扩展生态支持项目 Skills、单独配置的 MCP 服务、JavaScript 工作流扩展和命令行工具。可复用命令工具通过 `package.json` 的 `sigma.tools` 声明；个人临时配置仍可使用 `command_tools`，两者与 JS 工具共用工具目录、检索、权限和执行生命周期。示例与格式见[包与 MCP 服务器](docs/PACKAGES.md)。

## Skills 与仓库记忆

Skills 按需提供项目工作流程；仓库记忆默认从本地 Markdown 做 BM25 检索，Qdrant 混合向量检索只是可选后端，不会索引源码。Mini 实验尚未通过开关对照隔离出记忆对 Issue 修复率的影响。详情见[Skills 与包](docs/PACKAGES.md)、[记忆配置](docs/CONFIGURATION.md#repository-long-term-memory)、[架构说明](docs/ARCHITECTURE.md)和[Mini 记忆实验记录](evals/planned/skills-memory/repository-memory-status.md).

## 开发

进入 `go-runtime` 后，可构建并运行 Go 检查：

```powershell
go build ./...
go test ./...
```

基于 Docker 的任务和基准检查还依赖特定镜像、网络和测试夹具；执行前请查看评测协议。Sigma 使用 [MIT License](LICENSE)。

## 发布版本

推送 `v主版本.次版本.修订版本` 格式的 Git tag 后，GitHub Actions 会先运行测试和构建，再发布 Windows、Linux、macOS 的 x64 与 ARM64 二进制压缩包。每个压缩包包含 README 和许可证，发布页附带 `SHA256SUMS` 校验文件。查看[最新发布版本](https://github.com/sdaAlbert/sigma-agent/releases/latest)。
