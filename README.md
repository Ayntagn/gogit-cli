# git-cli

一个本地 Git 提交统计工具：递归扫描指定目录下的所有 Git 仓库，按提交邮箱过滤，统计最近 6 个月的提交，并在终端打印一张类似 GitHub 贡献图的热力图。

## 功能

- 递归扫描目录，自动发现其中的 Git 仓库（自动跳过 `vendor`、`node_modules`）
- 仓库列表持久化到 `~/.gogitlocalstats`，可随时手动增删
- 按作者邮箱过滤，只统计你自己的提交
- 输出最近 26 周（约 6 个月）的提交热力图，带 ANSI 颜色

## 编译

```bash
go build -o git-cli .
```

依赖 Go 1.26+（见 `go.mod`），使用 [go-git v5](https://github.com/go-git/go-git) 直接读取仓库，不依赖系统 git 命令。

## 使用

**第一步：添加要统计的目录**（只需做一次）

```bash
./git-cli -add ~/Documents/Code
```

会递归找出该目录下所有含 `.git` 的仓库，并把路径写入 `~/.gogitlocalstats`。

**第二步：查看统计**

```bash
./git-cli -email yourname@example.com
```

`-email` 需要填你 git 配置里的提交邮箱（`git config user.email`），只有匹配该邮箱的提交会计入统计。

### 参数

| 参数 | 说明 |
|---|---|
| `-add <目录>` | 递归扫描目录，把发现的 Git 仓库写入配置文件 |
| `-email <邮箱>` | 只统计该邮箱的提交（默认值是 `your@email.com`，实际使用必须显式传入） |

## 配置文件

`~/.gogitlocalstats`：每行一个仓库的绝对路径，由 `-add` 自动写入，也可以手动编辑增删。

## 工作原理

1. `-add` 时递归遍历目录，找到所有包含 `.git` 的文件夹，去重后追加到 `~/.gogitlocalstats`
2. 统计时对每个仓库用 `go-git` 打开，取 `HEAD` 的提交历史
3. 按提交者邮箱过滤，把每条提交换算成「距今天数」，归入 183 天（26 周）的格子
4. 按周日历排布输出热力图：提交数越多颜色越深，今天用特殊颜色标记

## 目录结构

```text
main.go   入口：flag 解析，决定执行扫描还是统计
scan.go   目录递归扫描、配置文件读写
stats.go  提交统计、热力图生成与打印
```

## 注意事项

- 只统计本地仓库 `HEAD` 可达的提交，其他分支上未合并的提交不计入
- 邮箱必须与 `git config user.email` 完全一致
- 热力图在普通终端里显示正常，浅色终端主题下可能需要调整配色
