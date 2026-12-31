# 刀序通 v1.0 地基版交付报告

本次从中断前的 Go 检查点续做。已交付 Windows x64 单文件程序、源码、说明、合成样本、配置与复验脚本。验收依据为 TASK.md 的 v1.0 执行边界。**验证范围为 Linux 自动化测试、Windows 静态检查与交叉构建。Windows 真机交互、控制器仿真、实际加工均未验证。**

## 一、交付内容

| 位置 | 用途 |
| --- | --- |
| `release-v1.0/DaoXuTong.exe` | 64 位 Windows GUI，程序标题及主界面显示 v1.0。默认配置内嵌，可单独运行 |
| `release-v1.0/README.md` | 中文使用说明，含试用流程、风险复核、配置规则、已知边界 |
| `release-v1.0/dialects.json` | 可编辑的双系统配置示例，与内嵌默认一致。与 exe 同目录时优先读取 |
| `release-v1.0/samples/` | 发那科与三菱各一份五段样本、一份锁定样本，另有 GBK 手选系统样本，共 5 份 |
| `go.mod`、`nc/`、`cmd/daoxutong/` | 标准库 Go 模块、独立 NC 核心与测试、Windows 界面及可在 Linux 运行的选择模型测试 |
| `build.sh`、`cmd/checkpe/` | 离线构建、干净复编、PE 结构与哈希校验 |
| `README.md`、`samples/` | 说明和合成样本的源文件 |

保留原有字节解析、模态跟踪、按刀分段、预览授权、导出、方言配置和 Win32 界面。只做 v1.0。顺序固定为文件追加顺序与文件内原段顺序。没有实现 v2.0 排序、同刀分组或 v3.0 坐标转换、机床档案和体检分级。

### 自检发现及处置

| 等级 | 问题与本轮修复 |
| --- | --- |
| 高 | 旧刀 H/D 寄存器可能掩盖新刀缺补偿。换刀后重核本刀 H/D，检查主轴启转当行的转速、切削起点和循环起始高度。后置 S 不再抹去首次 M3/M4 需要继承的转速 |
| 高 | 跨行注释内的字可能误触发换刀，条件跳段或冲突的 G80/G40/G49 可能误解锁。延续注释深度，锁定不确定的取消、宏、子程序及跨刀固定循环。未闭合注释或有歧义的程序边界禁止自动改写 |
| 高 | 若配置打乱 G90 与距离恢复顺序、把转速放到主轴启动之后，恢复状态可能错误。增加配置顺序校验，保留模板指令白名单 |
| 中 | 注释先出现百分号时可能删错字节，独立 N 标签重排可能重复。改按词法偏移去框架，默认保留标签，显式重排时独立标签也计数 |
| 中 | 非 XY 整圆最深 Z 与段末换坐标后的回退依据可能不明。无法推算时显示未知，段末缺有效 Z 依据标红，预览显示段末单位、坐标系与安全 Z。跨单位批次要求另行确认 |
| 中 | 回归测试一度发现缺 H 会使全文件过度锁定。将锁定条件收窄到边界本身的冲突或不确定性，保留缺补偿警告，复测通过 |

新增 `nc/safety_test.go`、PE 正反向检查、Win64 关键结构尺寸与偏移编译期断言、发布脚本和文档。没有使用真实 NC、加工记录或外部样本。交付限本工作区，没有上传或对外发送。

## 二、五条安全红线与验证

1. **原代码保真。** 按字节保存原行及换行。原始各段依次拼回等于输入。导出会调整外层 %、O 号、M02/M30，按快照插入必要头尾。只有勾选时才重排 N 或插入 M01。不改写原坐标、F、S 的数值和拼写。完整连续合并保留原段间过渡，测试逐行对比原正文和每行之后的状态，另核对新增安全尾。
2. **不确定时阻止默认导出。** 方言无唯一匹配须明确选择。缺状态、补偿未取消、异常行等进入红色卡片，默认不选。含红段的预览须额外接受风险。缺安全 Z、无法安全去框架等直接拒绝。
3. **不切断依赖。** 只在换刀切段。未闭合循环、补偿跨换刀时合为锁定段。宏、子程序依赖按全文件保守锁定。确认风险也不能选择锁内的单刀。
4. **原文件只读。** 文件名包含段号与刀号，合并标记为“合并_01”。预览时避开已有名字，写入时用 O_CREATE 和 O_EXCL 独占新建，验证了已有同名文件及预览后抢占文件名均未被覆盖。
5. **先预览再确认。** 准备阶段固定内容、目的地与文件名，获取预览后才能提交一次。未确认、未接受风险、空票、重复提交均被拒绝。先写本地确认 JSON，再写 NC。测试对落盘内容和确认记录中的 SHA-256 做了比对。

## 三、实际运行的测试

使用 `tools/go/bin/go`，版本 `go1.25.5 linux/amd64`。Linux 的 `go test ./...` 及禁用测试结果缓存的 `go test -count=1 -v ./...` 均通过，共 20 个 Test 函数和 1 个含 7 个固定种子的模糊测试。以下为最终版普通测试的一次输出。

```text
ok   nc-segmenter/cmd/checkpe      0.022s
ok   nc-segmenter/cmd/daoxutong   0.102s
ok   nc-segmenter/nc               0.312s
```

| 测试组 | 实际结果 |
| --- | --- |
| 双系统识别与编辑配置 | 通过。G05.1、G61.1，注释排除，无特征及冲突拒猜，手选和自定义表，模板越权或错序拒绝 |
| 分割与卡片 | 通过。双样本均为 T1→T2→T1→T3→T2，次数 1、1、2、1、2。含 N20T20M6、T/M06 分行、M06 后 T、单刀、注释内假换刀 |
| 状态与估算 | 通过。工件坐标、单位、平面、G90/G91、H/D、主轴、进给、冷却、循环与返回模式、XYZ 及安全 Z。第一段为 39/150 分钟、最深 Z 为 -1.5，循环段两项未知 |
| 往返与独立头尾 | 通过。双系统各五段按原序合并并回读，逐行正文和状态断言。各独立段再解析，核对首次切削有效状态、去重、切点继承和回退尾 |
| 异常与跨段锁定 | 通过。宏、子程序、条件取消、循环变体、补偿、未知码、无效 H/D、过低回退值及边界不清的拒绝路径 |
| 保真与写入 | 通过。GBK、UTF-8 BOM、CRLF、LF、末尾无换行、框架旁注释、文件防重名、预览确认、风险留痕、写后哈希 |
| 多文件与选段 | 通过。用户文件顺序、文件内原序、跳段恢复、M01 或直连、重编 O/可选 N、重复段号及混系统或不兼容编码拒绝 |
| 界面模型与 PE | 通过。选择顺序、红色详情、未应用新 Z 时拒绝、失败重算不破坏旧模型。伪造及截断 PE 被拒绝，正式 exe 通过独立 PE 检查 |

- 独立运行 `go test -run='^$' -fuzz='^FuzzParser$' -fuzztime=10s -parallel=2 ./nc`。最终一轮累计 19,170 次执行，输出 PASS。对任意字节检查解析不丢行、可分析程序分段拼回一致，并执行组合输出路径。此为限时抽测。
- `go test -count=1 -cover ./nc ./cmd/daoxutong` 显示语句覆盖率分别为 94.4% 和 95.0%。后者仅覆盖 Linux 可编译的界面模型，Windows 专用窗口代码未计入。
- `go vet ./...` 和 `GOOS=windows GOARCH=amd64 go vet ./...` 通过。Windows 目标的 `go list -deps` 中非标准库只有本模块的 nc 与 cmd/daoxutong，没有 net 或其子包。该项为依赖检查，未做 Windows 运行时网络监测。

## 四、构建与干净目录复验

在工作区根目录运行 `./build.sh` 可重新生成发布目录。运行 `./build.sh --verify-clean` 可同时执行干净复验。本轮最终命令为后者，退出码 0。

脚本使用 `tools/go`，指定本地工具链、工作区内的临时目录和缓存、`GOPROXY=off`、`GOSUMDB=off` 和 `CGO_ENABLED=0`。当前工作区不是可取版本信息的完整 Git 检出，单独探针曾报 `error obtaining VCS status: exit status 128`。脚本显式使用 `-buildvcs=false`，不依赖 Git 元数据。交叉构建核心命令如下。

```bash
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 tools/go/bin/go build -buildvcs=false -trimpath \
  -ldflags='-H=windowsgui -s -w -buildid=' -o release-v1.0/DaoXuTong.exe ./cmd/daoxutong
```

干净复验用 `mktemp` 在工作区 `.cache/` 新建独立源树，仅复制 go.mod、Go 源文件和测试、内嵌配置、五份样本、说明、构建脚本，工具链软链指向同一个获准使用的 `tools/go`。不复制原有编译缓存、测试缓存或发布物。子目录重新执行脚本，包含 Linux 测试、双目标 vet、Windows 构建和 PE 检查。最后 `cmp` 逐一比对两套 8 个发布文件，临时树随脚本退出清理。

最终执行的原始输出如下。

```text
go version go1.25.5 linux/amd64
ok  	nc-segmenter/cmd/checkpe	0.006s
ok  	nc-segmenter/cmd/daoxutong	0.011s
ok  	nc-segmenter/nc	0.117s
MZ PE@0x80 PE32+ machine=0x8664 subsystem=2 entry=0x75e20 bytes=2516992
SHA256 4a2c7c19db801a8a748fae7e7c48d2b5ba4feece432607661dad185ed79f10ba
Release v1.0 complete
Clean source copy, empty caches, same local Go toolchain
go version go1.25.5 linux/amd64
ok  	nc-segmenter/cmd/checkpe	0.007s
ok  	nc-segmenter/cmd/daoxutong	0.037s
ok  	nc-segmenter/nc	0.141s
MZ PE@0x80 PE32+ machine=0x8664 subsystem=2 entry=0x75e20 bytes=2516992
SHA256 4a2c7c19db801a8a748fae7e7c48d2b5ba4feece432607661dad185ed79f10ba
Release v1.0 complete
Clean rebuild matches all 8 release files byte for byte.
```

`cmd/checkpe` 读取 DOS 签名和 PE 偏移，通过标准库 debug/pe 检查 PE32+、AMD64、可执行且非 DLL、GUI 子系统 2 和入口落在有效可执行节内。另用 `sha256sum` 复核正式 exe 与上述哈希相同。发布目录共 8 个文件，程序、配置、说明内未检出本工作区绝对路径的字面值。没有把日志、测试缓存或构建探针装进发布目录。

## 五、Wails 偏差与实证

中断前的工作区已采用纯 Go Win32。复查 `go.mod` 及工作区，未找到可供离线构建的 Wails 源代码或模块。本轮复用已有的 `.cache/wails-probe`，其 go.mod 指定 `github.com/wailsapp/wails/v2 v2.10.2`，入口调用 `wails.Run(nil)`。在工作区模块缓存、禁用代理和校验服务的条件下重跑探针。

```text
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 GOPROXY=off GOSUMDB=off go build -mod=mod -o probe.exe .
go: downloading github.com/wailsapp/wails/v2 v2.10.2
main.go:2:8: module lookup disabled by GOPROXY=off
Wails probe exit = 1
```

该输出表明离线查找缺少依赖，未获得 Wails 模块，无法在本环境产出可验证的 Wails exe。按任务书允许的备选路径，保留 Go 标准库直接调用 Win32 的窗口，不需要 cgo、WebView2 或附加应用运行库。界面代码包含文件拖入和逐个追加、方言选择窗、段卡片与红色警告、只读详情、安全 Z 重算、勾选导出、顺序合并、O/N/M01 选项、预览及确认。没有为构建改动核心功能范围。

## 六、未测项与已知限制

- **Windows 真机未测。** 未实际运行 exe。启动、拖放、弹窗、文件与目录选择、列表绘制、DPI、键盘交互、中文与 GBK 显示、长路径和实际文件权限需在 Windows x64 检查。PE 与 ABI 检查不能替代这些操作。
- **未上机验证。** 全部自动化输入为虚构合成数据。未接触真实程序，未做数控系统仿真、机床空跑、单段或实际加工。方言表是特征识别，不能覆盖所有厂家参数、换刀副作用和扩展指令，也不做系统互译。
- **安全 Z 由用户核定。** 每批共用一个绝对值。需结合末端单位、工件坐标、当时的刀补状态和夹具核实。原段中已有的 G49 等仍会执行。程序不能推算装夹安全空间，未标红不保证可直接上机。
- **保守处理。** 不执行宏、不展开子程序。复杂依赖可能锁定整份文件，不能单选锁内某刀。识别不清的换刀或未知状态需人工核对。估时只覆盖可推算的直线切削，循环等不可靠场景显示未知。
- **编码及写入。** GBK 与 UTF-8 的判断存在字节歧义，界面和 JSON 中的非 UTF-8 注释可能显示为替换字符。原代码与输出哈希基于原始字节。载入和预览使用内存，未进行超大文件或极限负载测试。批量写入逐个新建，无法保证跨文件事务，失败后应核对已落盘文件。确认记录含本地路径和部分程序文本，应与加工文件同等保护。
