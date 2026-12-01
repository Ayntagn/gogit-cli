# gogit-cli

`gogit-cli` 是一个本地 Git 提交统计工具，按作者邮箱筛选提交，在终端显示类似 GitHub 贡献图的热力图和统计汇总。

## 功能

- 递归发现 Git 仓库，识别普通仓库的 `.git` 目录，以及 worktree 和已初始化子模块使用的 `.git` 文件。
- 用 `-add`、`-list`、`-remove`、`-prune` 管理仓库列表，用 `-config` 指定独立的列表文件。
- 自动识别 Git 的 `user.email`，也可以指定多个作者邮箱。
- 用 `-weeks` 调整统计周数，用 `-no-color` 或 `NO_COLOR` 关闭热力图颜色。
- 并发读取各仓库的提交历史，多个克隆中哈希相同的提交只统计一次。
- 汇总提交数、活跃天数、最长和当前连续提交天数，以及成功扫描和跳过的仓库数。

## 快速开始

在仓库根目录编译。`go.mod` 要求 Go 1.26.3 或更新版本。

```bash
go build -o gogit-cli .
```

将 `~/Documents/Code` 换成你的项目目录。首次使用或有新仓库需要加入列表时，运行 `-add`。

```bash
./gogit-cli -add ~/Documents/Code
./gogit-cli
```

第二条命令使用自动识别的 Git 邮箱，显示过去 26 个完整周和本周截至今天的统计。每周从周日开始。未指定邮箱时，程序先运行 `git config --get user.email`，可读取当前工作目录所属仓库的配置。如果未取得邮箱，再尝试直接读取全局 Git 配置。

## 常用命令

```bash
# 统计多个作者邮箱
./gogit-cli -email 'work@example.com,personal@example.com'

# 显示过去 12 个完整周和本周截至今天的统计
./gogit-cli -weeks 12

# 关闭颜色
./gogit-cli -no-color

# 列出仓库、从列表移除指定仓库、清理失效路径
./gogit-cli -list
./gogit-cli -remove ~/Documents/Code/old-project
./gogit-cli -prune
```

可以用 `-config` 为工作项目保存单独的仓库列表。添加、查看和统计时使用同一个文件。

```bash
./gogit-cli -config '~/.gogit-work-repos' -add ~/Documents/Work
./gogit-cli -config '~/.gogit-work-repos' -list
./gogit-cli -config '~/.gogit-work-repos' -email work@example.com
```

列表默认保存在 `~/.gogitlocalstats`，每行一个仓库路径。添加时写入去重后的绝对路径，也可以手动编辑列表。使用自定义文件时，请先确保其父目录已存在。

## 参数

| 参数 | 说明 |
|---|---|
| `-config <路径>` | 指定仓库列表文件，默认是 `~/.gogitlocalstats`。适用于统计和仓库管理，支持 `~` 展开。 |
| `-add <目录>` | 递归扫描指定目录，将发现的仓库加入列表。扫描时跳过 `.git`、`vendor` 和 `node_modules` 子目录，也跳过子目录的符号链接。 |
| `-list` | 每行列出一个已跟踪的仓库路径，列表为空时显示提示。 |
| `-remove <仓库路径>` | 从列表移除指定路径，仅修改列表文件。 |
| `-prune` | 从列表移除已不存在的路径，以及没有 `.git` 目录或普通文件的路径。 |
| `-weeks <周数>` | 过去完整周的数量，取值为 1–104 的整数，默认 26。统计也包含本周截至今天的日期。 |
| `-no-color` | 关闭热力图的 ANSI 颜色。默认启用颜色，`NO_COLOR` 为任意非空值时也会关闭颜色。 |
| `-email <邮箱[,邮箱...]>` | 按作者邮箱筛选。多个邮箱用逗号分隔，忽略首尾空白、空项和大小写。省略或未提供非空邮箱时，自动读取 Git 的 `user.email`。 |
| `-h`、`-help` | 将命令行帮助输出到 stderr。 |

`-add`、`-list`、`-remove`、`-prune` 每次最多使用一个。这些操作无需配置邮箱。省略这四个参数时，程序显示统计。

## 统计结果

程序用 `go-git` 读取提交历史，将匹配提交的作者时间换算为本地日期，再按日期归入热力图。热力图末尾会打印一行汇总。

```text
Summary: 7 commits across 6 active days | longest streak: 4d | current streak: 2d | repos: 1 (1 skipped)
```

有至少一次符合条件的提交就算一个活跃日，最长和当前连续天数都在图示日期范围内计算。当前连续天数从今天向前计算，若今天没有提交则从昨天开始。`repos: 1 (1 skipped)` 表示成功扫描 1 个仓库，另有 1 个被跳过。

## 常见问题

- **少了某些提交**。统计范围限于 `HEAD` 可达的历史。浅克隆会在浅边界停止遍历，边界提交本身符合条件时仍会计入。
- **无法识别邮箱**。用 `-email` 指定邮箱，或运行 `git config --global user.email "you@example.com"` 设置默认邮箱。
- **统计时提示仓库被跳过**。遇到空仓库、路径丢失或历史损坏时，程序会向 stderr 写入警告并继续统计其他仓库。可用 `-prune` 清理失效路径。对于仍有 `.git` 目录或文件的损坏仓库，可用 `-remove` 移出列表。
- **浅色终端或管道输出**。用 `-no-color` 关闭颜色，或用 `NO_COLOR=1 ./gogit-cli | less` 将纯文本输出交给其他命令。

## 开发与测试

```bash
go vet ./...
go test -race -v ./...
```

推送到 `main` 或提交以 `main` 为目标的 Pull Request 时会触发 GitHub Actions CI。CI 在 Ubuntu 上使用 `go.mod` 指定的 Go 版本，运行上述检查和测试，再执行 `go build ./...`。 [查看 CI 配置](.github/workflows/ci.yml)

## 目录结构

```text
.
├── .github/
│   └── workflows/
│       └── ci.yml           CI 配置
├── .gitignore               Git 忽略规则
├── README.md                使用说明
├── go.mod                   Go 版本和依赖
├── go.sum                   依赖校验和
├── main.go                  命令行参数解析和邮箱识别
├── main_test.go             参数、命令和邮箱识别测试
├── scan.go                  目录递归扫描和仓库列表管理
├── scan_test.go             仓库发现和列表管理测试
├── stats.go                 提交统计、热力图和汇总
└── stats_test.go            提交筛选、热力图和汇总测试
```
