# 刀序通 · NC Segmenter v1.0.14 交付报告

《审核报告-Pirten-v1.0.13.md》分级清单中的唯一一项 **低01 已修复**。原例在旧版 4 组均复现，在本版 4 组均于解析前拒绝。原有预览、风险批准和最终确认规则保持不变。

## 发布物

- [DaoXuTong.exe](release-v1.0.14/DaoXuTong.exe) 是 Windows amd64 单文件 GUI，大小为 **2,673,664 字节**。
- SHA-256 为 `7af9a29190aba08137fd5549ea99bb43aeb9d6257e83c49ef74f25d270cf889d`。
- [使用说明](release-v1.0.14/README.md)、`dialects.json` 和 5 份合成样本随 exe 放在 `release-v1.0.14/`。源码、自动化测试和 `build.sh` 保留在项目源树。

## 低01　拒绝负的来源序号

旧版将非零整数直接用作原批次序号。用发那科、三菱两套五刀合成样本各取两份不同目录的同名来源，分别传入 `AnalyzeFile(-1, …)` 和 `AnalyzeFile(0, …)`。各选段02，使用 O4200、安全 Z40，分别独立导出和合并。旧版在普通确认后，4 组预览与回读的确认记录都含“文件 -1”和“文件 02”。

[Config.AnalyzeFile](nc/segment.go#L326) 现在先检查来源序号。负数返回 `nil` 和错误，例如“文件序号不能为负数（收到 -1）。0 表示自动编号，原文件序号从 1 开始”。调用方即使把失败返回的空指针交给 `Prepare`，也拿不到计划和确认凭据。两个相同负号分别在分析时被拒绝。正整数保留原号，`AnalyzeFile(0, …)` 和 `Analyze` 仍按传给 `Prepare` 的输入位置从 1 编号，最终重号仍拒绝整批。接口注释和 [README 编号规则](README.md#L90) 已同步更新。

界面沿用载入顺序 `i+1`。主窗、页头、弹窗和确认记录共用的 `nc.Version` 已更新。与上版比对，`nc/export.go` 仅改版本常量，`nc/merge.go` 和 `nc/review.go` 未变。

## 回归结果

[两项新增测试](nc/review_v114_test.go) 均覆盖发那科、三菱及独立、合并两种输出方式。新增 NC 输入均取自 `samples/`，部分对照仅替换合成工序注释以区分同名来源。

| 检查 | 实测结果 |
|---|---|
| `TestV114NegativeFileNumbers` | 32 组通过。覆盖原例及反序、两个 −1、单独的最小 int、−17 与 7 两序、0／−2／7 正反序。逐份检查负值、原因和有效范围，失败时无程序对象、无预览计划。零值凭据在普通确认和附加风险批准下都无法写入。目录为空，输入字节、选段、指针及同批合法程序对象未变 |
| `TestV114ValidFileNumbers` | 20 组通过。覆盖纯 `Analyze`、两个 0、保留 7 与 0 两序、最大 int 与 1。核对标题、工序标记和输入序号。未确认时目录为空，普通确认后回读的记录与预览相同，拟输出文件名及实写 NC 字节与纯 `Analyze` 对照一致 |
| 既有回归 | `TestV113MixedFileNumbers` 48 组、`TestV113BatchNumberConflicts` 3 组、`TestV112PlanFileNumbers` 4 组通过。界面模型的 `TestV112SameNamePreflight` 和 `TestV113SameNameDetail` 各 16 组通过 |
| 跨版本对照 | 临时探针对上版源码副本和本版各跑 40 组。两份同名来源选第二段或全部五段，分别使用纯 `Analyze`、0+0、7+0、0+7、1+2。预览文字、风险标记、拟输出名称和 NC 字节逐项一致。拒绝最终确认后目录为空 |
| 界面过滤 | 另用 Linux 内存控件测试三份同名文件，仅选第 2 份、选第 1 和第 3 份、选第 2 和第 3 份的段02。12 组卡片及预览保留载入序号，确认后回读记录、正文顺序和散列均相符 |

既有测试通过了原段重拼、按原序合并、切点状态与安全头检查，核对了坐标、进给和转速。异常段标红且默认不选，循环、宏和子程序跨刀锁定，原文件及占名保护，预览与确认拦截等安全回归均通过。

## 测试与构建

使用工作区 `tools/go` 的 Go 1.25.5，在 Linux amd64 离线运行。产品沿用纯 Go Win32 和标准库，关闭 cgo、模块代理、在线校验和工具链自动下载。另在独立空模块缓存中复跑 Wails v2.10.2 选型探针，退出 1，提示 `module lookup disabled by GOPROXY=off`。当前离线环境缺少该依赖，未下载任何模块。

| 检查 | 实测结果 |
|---|---|
| `go test -count=1 -v ./...` | 退出 0。**127 个普通顶层测试通过**，checkpe 1、daoxutong 35、nc 91。另有 FuzzParser 固定语料 7 个通过。失败 0、跳过 0。未重复计入子用例、临时探针和重编轮次 |
| 解析器短时模糊测试 | `go test -count=1 -run '^$' -fuzz '^FuzzParser$' -fuzztime=6s -parallel=2 ./nc` 通过，执行 8,724 次。检查解析行和成功分析后的原段字节重拼 |
| 源码与样本 | `gofmt -l cmd nc` 无输出。对照上版源码副本，45 份既有测试文件全部保留，仅两处记录版本断言更新。5 份样本的 SHA-256 与改动前一致。构建脚本只更新目录和完成提示的版本号，Go 自动探测未改 |
| `./build.sh --verify-clean` | 退出 0。工作区及独立空缓存源树两轮均通过 Linux 测试、Linux 和 Windows amd64 的 `go vet ./...`、Windows 交叉编译及 PE 校验。**8 个发布文件逐字节一致** |
| 独立校验 | `go run ./cmd/checkpe release-v1.0.14/DaoXuTong.exe` 通过。MZ、PE 偏移 0x80、PE32+、机器 0x8664、GUI 子系统 2，入口 0x761e0 在可执行节内。另核对 exe 摘要、说明、配置及样本。主窗、页头和弹窗标题均检出 v1.0.14 |
| 构建信息 | `go version -m` 显示 windows/amd64、CGO_ENABLED=0、trimpath。Windows GUI 依赖列表共 98 项，未列出 net 或其子包。Windows 界面测试程序已交叉编译 |

## 未测项与边界

- 未在 Windows 启动 exe，未执行 Windows 专属的 `TestV109WindowsReview` 和 `TestV111WindowsSourceEncoding`。未实测原生 CP936、控件绘制和回读、键鼠、拖放、弹窗及多屏缩放。
- 未做长时模糊、并发故障、断电、网络盘或运行时联网跟踪。未穷举所有编码、方言配置及操作顺序。
- 未使用真实 NC 或加工数据，未连接机床、控制器或仿真器，未验证装夹、行程、碰撞、空运行、单段或实切。软件测试不能代替上机前验证。本次仅在工作区交付，未对外上传。
