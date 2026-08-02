# go-cli 项目结构详解

> 终端版 GitHub 贡献热力图：扫描本地目录里的 git 仓库，按邮箱统计最近 6 个月的提交，输出 ASCII 热力图。
> 技术栈：Go 1.26.3 + go-git v5（`github.com/go-git/go-git/v5`，已从废弃的 src-d v4 迁移）。

## 文件树

```text
go-cli/
├── go.mod                  # 模块定义：module go-cli / go 1.26.3 / require go-git v5.19.2
├── go.sum                  # 依赖校验和（go mod tidy 生成，104 行）
├── main.go                 # ① 入口：flag 解析 + 命令分发（-add / -email）
├── scan.go                 # ② 扫描层：递归找 git 仓库 + 配置文件(~/.gogitlocalstats)读写
└── stats.go                # ③ 统计层：git 历史遍历 + 183 天计数 + 热力图渲染
```

依赖关系：`main` → `scan`（`-add` 路径）/ `stats`（`-email` 路径）；`stats` 依赖 `scan` 的配置文件读取函数。

## 一、main.go：入口与分发（7 行起）

| 位置 | 函数 | 职责 |
|---|---|---|
| main.go:7 | `main()` | 定义 `-add`（要扫描的文件夹）和 `-email`（统计邮箱，默认 `your@email.com`）两个 flag；`-add` 非空 → `scan(folder)`；否则 → `stats(email)` |

要点：两个功能互斥，`-add` 优先；`-email` 必须显式传值，默认值不会命中任何提交。

## 二、scan.go：扫描层

### 配置读写（~/.gogitlocalstats）

| 位置 | 函数 | 职责 |
|---|---|---|
| scan.go:14 | `getDotFilePath()` | 返回配置文件路径：`$HOME/.gogitlocalstats`（硬编码，无环境变量覆盖） |
| scan.go:25 | `openFile(filePath)` | 追加/写模式打开；不存在则创建。注意：**只用于读（O_APPEND 但实际当只读用）**，写走 `ioutil.WriteFile` |
| scan.go:41 | `parseFileLinesToSlice(filePath)` | 把配置文件按行读成 `[]string`（每行一个仓库路径） |
| scan.go:59 | `sliceContains(slice, value)` | 判断切片是否含某值（去重用） |
| scan.go:68 | `joinSlices(new, existing)` | 合并两个切片，**保持去重**（保留 existing 顺序，new 中不重复的追加） |
| scan.go:77 | `dumpStringsSliceToFile(repos, filePath)` | 把仓库列表按行整体覆写回配置文件 |
| scan.go:82 | `addNewSliceElementsToFile(filePath, newRepos)` | 读旧列表 → 合并新列表（去重）→ 写回。**多次 -add 的幂等入口** |

### 目录扫描

| 位置 | 函数 | 职责 |
|---|---|---|
| scan.go:88 | `recursiveScanFolder(folder)` | 递归扫描入口，包装 `scanGitFolders` |
| scan.go:92 | `scan(folder)` | `-add` 的实际处理：打印找到的仓库 → 扫描 → 写入配置文件 |
| scan.go:100 | `scanGitFolders(folders, folder)` | **DFS 递归核心**：遍历目录项；发现名为 `.git` 的子目录 → 其父目录是一个仓库，记入结果并停止下钻；`vendor/`、`node_modules/` 直接跳过；其余目录继续递归 |

扫描规则总结：只认"直接含 `.git/` 的目录"；嵌套仓库各自独立记录；忽略 vendor/node_modules。

## 三、stats.go：统计层

### 常量与类型（stats.go:12-18）

```go
daysInLastSixMonths  = 183    // 统计窗口：6 个月按 183 天
outOfRange           = 99999  // 哨兵值：超过 6 个月的提交
weeksInLastSixMonths = 26     // 热力图列数（183/7 ≈ 26 周）
type column []int             // 一周 7 天的提交数（热力图的一列）
```

### 主流程

| 位置 | 函数 | 职责 |
|---|---|---|
| stats.go:20 | `stats(email)` | `-email` 入口：`processRepositories` 收集数据 → `printCommitsStats` 渲染 |
| stats.go:25 | `processRepositories(email)` | 初始化 `map[int]int`（key=距今天数 183..1，value=提交数）；从配置文件读仓库列表，逐个调 `fillCommits` 累加 |
| stats.go:42 | `fillCommits(email, path, commits)` | **核心统计函数**：`git.PlainOpen(path)` 打开仓库 → `repo.Head()` 拿 HEAD → `repo.Log(&git.LogOptions{From: ...})` 遍历全部提交 → 对每个 commit：算距今天数 + 邮箱精确匹配 → `commits[daysAgo]++` |

### 时间工具

| 位置 | 函数 | 职责 |
|---|---|---|
| stats.go:80 | `getBeginningOfDay(t)` | 取当天零点（统计按天归并） |
| stats.go:86 | `countDaysSinceDate(date)` | 从提交时间逐日加 24h 数到"今天零点"；超过 183 天返回 `outOfRange` 哨兵 |
| stats.go:99 | `calcOffset()` | 今天是周几 → 偏移量（周日=7 … 周六=1），用于热力图"今天"列对齐 |

### 热力图渲染

| 位置 | 函数 | 职责 |
|---|---|---|
| stats.go:123 | `printCommitsStats(commits)` | 渲染入口：排序 key → 分周 → 打印 |
| stats.go:129 | `sortMapIntoSlice(m)` | 把 map 的 key（天数）排序成切片 |
| stats.go:141 | `buildCols(keys, commits)` | 按 `week = k/7`、`dayinweek = k%7` 把 183 天分组成 26 个 `column` |
| stats.go:163 | `printCells(cols)` | 主渲染循环：每周 7 天逐格打印，含"今天"高亮 |
| stats.go:188 | `printMonths()` | 打印顶部月份刻度（从 6 个月前开始每周推进） |
| stats.go:208 | `printDayCol(day)` | 打印左侧星期刻度（Mon/Wed/Fri） |
| stats.go:222 | `printCell(val, today)` | 单个格子的 ANSI 颜色渲染：0=灰、1-4=深色、5-9=黄、≥10=绿、今天=紫 |

## 数据流（一次完整使用）

```text
一、添加仓库：./go-cli -add <dir>
main() → scan(dir)
  → recursiveScanFolder → scanGitFolders      # DFS 找所有含 .git 的目录
  → addNewSliceElementsToFile                 # 读旧配置 + 去重合并
  → ~/.gogitlocalstats                        # 每行一个仓库路径

二、统计：./go-cli -email <you@example.com>
main() → stats(email)
  → processRepositories
      ├── parseFileLinesToSlice(~/.gogitlocalstats)   # 仓库列表
      └── 每个仓库 → fillCommits
            ├── git.PlainOpen(path)                    # go-git v5
            ├── repo.Head() → repo.Log(...)            # 全量提交历史
            └── 邮箱匹配 ? commits[距今天数]++          # map[int]int
  → printCommitsStats → buildCols → printCells
  → 终端 ASCII 热力图（26 周 × 7 天，ANSI 颜色）
```

## 关键设计点

1. **`map[int]int` 即"距今天数 → 提交数"**：key 1..183，天然按天聚合，排序后即时间轴。
2. **`outOfRange` 哨兵值**：超过统计窗口的提交不进 map，避免数组越界语义（用 map 其实是防负数 key）。
3. **周对齐**：`buildCols` 用 `k/7` 和 `k%7` 把天数映射到周列；`calcOffset` 保证"今天"落在正确格子。
4. **邮箱精确匹配**：`c.Author.Email != email` 大小写敏感——统计为 0 时先检查邮箱。
5. **纯函数分层**：scan 管"找到仓库"，stats 管"算数+渲染"，main 只管分发，适合作为 CLI 项目的结构范本。

## 依赖

- 直接依赖：`github.com/go-git/go-git/v5 v5.19.2`
- 主要间接依赖：`go-billy/v5`（虚拟文件系统）、`gcfg`（git config 解析）、`go-crypto`（签名校验）、`go-winio`/`circl`（平台适配）

## 已知注意点（未修改，按需加固）

- `fillCommits` 里 `git.PlainOpen` 失败直接 `panic`：配置文件里的路径被删除会导致程序崩溃。
- 浅克隆仓库（`--depth 1`）只有 1 条提交，统计无意义。
- `openFile` 语义略怪（读路径用了 O_APPEND|O_WRONLY），不影响功能但读代码时别被误导。
- 可改进方向：panic → error 返回、邮箱大小写不敏感、多仓库并发统计（goroutine + WaitGroup）、用 `os.ReadFile` 替换 `ioutil`。
