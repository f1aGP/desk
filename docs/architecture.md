# Desk 项目架构

Desk 在同一仓库中维护独立运行的 Vite 前端和 Go + Gin API。主线是「教材阅读 → 就地提问 → 伴学讲解」，书桌和书架是学习入口。书架按编号打开收藏夹，点文件名或纸页按教材 ID 进入阅读器，离线时可主动打开示例讲义，阅读不调用 Go Runtime；左侧 GitHub 页签切换到伴学，右侧保留教材。

```text
index.html / src/main.js   默认首页：书桌、书架与教材阅读（旧 /desk/ 跳转到 /）
src/
  desk/                    桌面样式、钟表、台历与教材导入
  binder/                  书架热区、编号收藏夹、单环目录册和纸窗阅读入口
  lesson/                  PDF 阅读、便签、旁批、伴学面板与示例讲义
  assets/                  构建时处理的字体、纸纹等素材
  vendor/                  DEsk 场景、动画移植与上游素材清单
public/                    原样发布的 DEsk 素材与许可证
catalog/                   内置课程种子；前端也用作离线目录
cmd/desk/                  唯一后端入口：配置与启动
internal/api/              Gin 路由、依赖组装、HTTP 参数和响应
internal/reading/          科目、章节、章节进度、教材导入与原文定位
internal/agent/            Runtime、Tutor、模型客户端、教学模式和工具
internal/memory/           聊天记录、教学偏好、记忆与计划的持久化
internal/database/         SQLite 连接、建表、目录种子和迁移
internal/domain/           共享错误 ErrMissing、InvalidInput
scripts/                   素材重建与本机 DeepSeek 密钥配置工具
tests/                     前端浏览器测试
```

## 新增后端功能时，代码放哪里？

`cmd/desk/main.go` 通过 `database.OpenLocal()` 打开数据库。`api.NewRouter` 把同一个 `*sql.DB` 传给 `reading.NewStore` 和 `memory.NewStore`，组装阅读服务和 Agent。两套 Store 不各开一个库，也不负责关库。`reading` 和 `memory` 互不依赖，`agent` 可以使用两者，只有 `api` 依赖 Gin。

| 要改什么 | 从哪里读起 |
| --- | --- |
| 数据库连接、版本迁移 | `internal/database/sqlite.go`、`migrations.go`。已有库会跳过完成的迁移，新表不能只加到首次建库的 `catalogSchema`。 |
| 阅读数据与查询 | `internal/reading/models.go` 定义普通 Go 结构体，不是 ORM。`store.go` 查科目、章节和教材，`progress.go` 保存**最近章节**，并非 PDF 页码。 |
| 组合教材操作 | `internal/reading/service.go`。`ImportPDF` 协调保存和解析；`Document(ctx, subject, id)` 先核对归属，返回的文档可打开原件、取锚点或查邻文。HTTP 和未来的 Agent 工具可以直接复用。 |
| 模型与工具 | `internal/agent/runtime.go` 处理有历史的 `/turn`，`tutor.go` 处理无历史的 `/tutor/ask`，`provider.go` 访问模型，`tools.go` 校验工具建议，`skills.go` 管教学模式。 |
| 聊天、偏好和学习记录 | `internal/memory/models.go` 定义数据，`store.go` 读写 SQLite。`SaveTurn` 用一个事务保存一问一答与待确认建议。 |
| 新增 HTTP 接口 | 在 `internal/api/` 解析请求、转换错误、返回响应，在 `router.go` 或已有路由组中注册。业务函数接收标准 `context.Context`。 |

**PDF 续读**使用 `internal/reading/models.go` 的 `ReadingPosition` 和 `internal/reading/position.go`。阅读位置不是 Agent 长期记忆。执行 `go test ./internal/api -run TestPDFInkAndResume` 可用模拟模型与模拟提取器检查旁批和续读接口。

## 现在的运行路径

- **书桌工作台**：`/` → `index.html` → `src/main.js` → DEsk 书桌与书架 → `binder/` 单环收藏夹 → `lesson/` 教材阅读器；示例讲义的提问带章序走 `/turn`；PDF 问答和自然语言圈画走 `/coach`，独立旁批面板走 `/ink`。科目与章节可从 `catalog/courses.json` 离线展示；章内手记写入浏览器的 `localStorage`。
- **后端**：`cmd/desk/main.go` 加载配置与 SQLite，调用 `internal/api/router.go` 注册全部 API。`internal/agent/runtime.go` 和 `skills.go` 组织伴学，`provider.go` 对接模型。示例讲义问答历史按科目区分，PDF 普通问答按教材区分。PDF 解析由 Go 启动本地 Python 子进程，无需独立部署。
- **部署边界**：前端使用相对路径 `/api/...`。Vite 开发和预览时统一代理到 `127.0.0.1:8080`，可通过 `DESK_API_TARGET` 覆盖；生产环境由静态站点的反向代理将 `/api` 转给 Go，保留原始 `Host` 以通过后端同源检查。Go 不托管 `dist/`。Playwright 的 `--mode test` 预览禁用 API 代理，避免关页时的进度请求写入真实书库。

阅读进度、问答便签和疑问卡分别保存。重开教材时先恢复阅读位置，学生也能从批注跳回上次提问的原段。后续规划见[伴学目标与验收场景](learning-goals.md)。

## 本地联调

在项目根目录分别运行 `go run ./cmd/desk` 和 `npm run dev`。后端端口由 `DESK_PORT` 覆盖，数据库路径由 `DESK_DATA` 覆盖，默认 `data/study.sqlite`。联调不同端口时，前端代理也要指向对应地址。

```bash
curl -i --noproxy 127.0.0.1 http://127.0.0.1:8080/api/subjects/os/chapters/3/context
curl -i --noproxy 127.0.0.1 http://127.0.0.1:8080/api/subjects/os/progress
curl -i --noproxy 127.0.0.1 http://127.0.0.1:8080/api/subjects \
  -H 'Content-Type: application/json' -d '{"title":"编译原理"}'
curl -i --noproxy 127.0.0.1 http://127.0.0.1:8080/api/subjects/os/materials \
  -F 'file=@教材.pdf'
```

## 课程与教材数据

- `subjects` 是书架上的学习单元，`chapters` 从属于 `subjects`。章节的 `id` 用于关联进度，`position` 只负责章序；修改章序不会把进度关联到别的章节。现有查章节接口仍接收章序，并返回 `chapter_id`。
- 数据库首次升级时从 `catalog/courses.json` 导入内置课程，并在事务内把旧的进度章序转换为章节 ID。旧记录找不到对应章节时，升级失败并保留原表，不自动删除记录；重启不会覆盖已编辑的目录。
- `POST /api/subjects` 接收 `title`，服务端生成科目 ID；成功返回 `201` 及 `id`、`title`。只创建科目，不生成章节或教材，也不会直接更新前端书架。
- `POST /api/subjects/:id/materials` 给已有科目上传一份教材，表单文件字段为 `file`，成功返回 `201` 和教材元数据。`SavePDF` 将文件保存到非公开的 `data/materials/`（由 Gin 入口指定），再写入 `materials` 表；写库失败会尝试删除已保存的文件。上传初步检查 `%PDF-` 文件头，单文件上限 32 MiB。书架和收藏夹内都可以打开上传窗口。`src/binder/collections.js` 以 `binder-slots.json` 的书脊顺序生成 01–10 的显示编号，沿用每个位置的科目 ID 关联原有教材，不用编号作为数据库主键。
- 上传后，本地解析器生成逐页 Markdown、PDF 自带书签和提取的图片，并在 `.parsed/blocks/` 按 PDF 页保存稳定的文本块 ID、正文和归一化坐标；对应页面旋转由解析器处理。产物只在解析完成后整体发布。接口返回 `parse_status: ready` 或 `failed`；失败时仍保留原文件和教材记录。默认用项目 `.venv` 的 Python，也可用 `DESK_PDF_PYTHON` 指定解释器。当前不调用大模型，也不开 OCR。
- `pdf_pages.py` 从同一个 PyMuPDF TextPage 生成段落和字符坐标。`.parsed/pages.json` 保留逐页 Markdown 与书签；`.parsed/evidence-v1/<页码>.json` 保存对应物理页的原文行、段落 ID、版式、字符坐标与对齐成功的 Markdown。匹配须唯一，合并段落只在整块文字一致时拆回原行，未对齐时保留原文。单页读取和回查命中缓存时直接由 Go 处理；章节、搜索等仍调用 Python 选择证据。旧教材缺页缓存或格式损坏时按页重建，不重新跑整书 Markdown 转换。缓存按 PDF 大小和纳秒修改时间失效。超出单页 320 行、16000 字、单行 600 字或含替换字符时拒绝将残缺结果交给模型。
- 解析适配参考 [DeepTutor 的 PyMuPDF4LLM 引擎](https://github.com/HKUDS/DeepTutor/blob/c929888e783bcf55d73444eb838a7e1e032db0b0/deeptutor/services/parsing/engines/pymupdf4llm/engine.py)（DeepTutor 为 Apache-2.0）；Desk 使用同一解析库而未引入 DeepTutor 源码。PyMuPDF 系列依赖另适用 AGPL-3.0 或 Artifex 商业许可，发布前须核对依赖许可。
- `GET /api/subjects/:id/materials` 返回当前收藏夹全部 PDF 的元数据 `{"materials":[...]}`，按 ID 降序；空夹返回空数组。目录册按所选文件的 ID 请求原文件，不再自动打开最近上传的一份。
- PDF 阅读 API 以 `/api/subjects/:id/materials` 开头：`GET /latest` 返回该科最近上传的 PDF 或 `material: null`；`GET /:material/file` 提供原文件并支持 HTTP Range；`GET /:material/pages/:page` 只返回锚点坐标；`GET /:material/pages/:page/nearby/:block` 取锚定文本及同页最多各一段前后邻文（按栏重叠和距离筛选）。处理函数位于 `internal/api/pdf_reader.go`，教材查询在 `internal/reading/store.go`，文档归属校验和邻文用例在 `internal/reading/service.go`，文件读取与邻文筛选在 `internal/reading/pdf_reader.go`。所有读取都核对教材与科目的关系。
- `src/lesson/pdf-reader.js` 按需加载 `pdf-view.js`，用 PDF.js `PDFViewer` 管连续渲染、缩放、文字层与全文查找。定位思路参考 [408 Guided Reader](https://github.com/1433223-afk/408-guided-reader/tree/a1c6db4d10828ed8decdb93d50c9dbec2cdebc5e/src/reader_service)，Desk 使用 PyMuPDF，未接入 OCR。`pdf-threads.js` 以原页坐标重建问答便签，页边展开与左侧列表共用 `reader-coach.js`。已移除手动贴纸，旧 `desk-pdf-notes-v1` 数据不再读取或修改。
- 参考 [408 Guided Reader 的回答渲染](https://github.com/1433223-afk/408-guided-reader/blob/6aaf04beb7160662fe58e4d3a2d85c5cda3489e7/src/reader_service/static/assistant-render.js) 和[讲解策略](https://github.com/1433223-afk/408-guided-reader/blob/6aaf04beb7160662fe58e4d3a2d85c5cda3489e7/src/reader_service/assistant/skills/assistant-explanation/SKILL.md)，`assistant-answer.js` 只给伴学回答解析 Markdown，禁用原始 HTML、外链与图片，用 DOMPurify 白名单过滤，再把已核对的编号替换成跳转按钮。公式按需加载 KaTeX，禁用可信命令。学生问题保持纯文本。
- `GET` / `PUT /api/subjects/:id/materials/:material/position` 访问 `reading_positions`，每份教材一条记录。`locator` 是从 1 开始的物理页码，`source_anchor` 用 `y:比例` 表示页内垂直偏移。首次默认从第 1 页开始。旧 `/progress` 仍只返回每科最近章节（没有记录时 `progress: null`）。
### PDF Agent

PDF 伴学主链路使用 [Eino Graph](https://www.cloudwego.io/zh/docs/eino/core_modules/chain_and_graph_orchestration/) 做条件分支和有界循环。图只编译一次，每轮的模型消息、工具调用 ID、原文及候选标记相互隔离。

```text
开始 → decide（模型选择）┬→ retrieve（整组校验、查书、编号）→ decide
                       ├→ annotate（核对行号、原句与讲解）→ 结束或纠错
                       └→ verify（核对回答和引用）→ 结束或纠错
结束 → 候选预览或事务保存；纠错 → decide
```

- `internal/agent/pdf_graph.go` 负责调度；不让模型直接写库。普通问答可继续查书；Strict 模式读完一节，或整章批注已取到所请求范围的章节摘句后，关闭读工具，只提供交付工具。合法批注不再请求一轮总结。兼容模式和严格模式都必须通过本地校验。
- `internal/agent/pdf_strict.go` 适配 DeepSeek 严格工具格式：对象字段全部必填、禁止额外字段；服务端不支持的长度和数量限制仍由 Go 校验。严格模式的 `answer_pdf` 以段落和行号数组提交讲解，程序据此生成引用。普通文字中的 `[[行号]]` 仍走同一校验。严格格式不等于语义正确。运行 `go test ./internal/agent -run TestStrict` 可验证协议、范围、工具关闭和错引重试。真实模型验收须显式设置 `DESK_LIVE_EVAL=1`，会产生模型用量。
- `POST /api/subjects/:id/materials/:material/pages/:page/coach` 接收 `{"text":"前三章先复习什么？"}`，返回 `answer`，可带 `sources`（原文位置）、`batches`（已保存的笔迹）或 `confirm`（候选笔迹的一次性确认凭据）。普通问答发送问题、文件名、页码和 `pdf:<教材ID>` 最近 8 条消息，不预读整页。`selection` 非空时先唯一核对，禁止其他读工具，不带书名、普通聊天或整页，不写入普通聊天历史。
- 选段正式回信返回 `thread`。SQLite 的 `pdf_threads` 按教材 ID、文件版本、物理页、选段原文和逐行位置区分便签；`pdf_thread_turns` 保存每轮问答、出处、步骤和笔迹 ID，与本轮新增笔迹在同一事务提交。教材下 `GET /threads` 返回便签索引，`GET /threads/:thread` 回放整张便签，`DELETE /threads/:thread` 删除便签及其问答而保留独立旁批。`/coach` 追问携带 `thread_id` 和 `selection`，原页核对一致才附本便签最近 4 轮（每条最多 1200 字）。历史不增加读取和落笔授权。
- 普通回答的 `PUT /pins/:message` 只按本教材消息 ID 读取已保存回答，逐处 `Recheck` 复核引文文字和坐标。`pdf_pins` 按消息去重，保存教材版本和首条引文位置，不复制对话或创建笔迹。`GET /threads` 同时返回带 `message_id` 的普通问答入口与带 `id` 的选段便签。`GET /pins/:message` 可在最近四轮之外回放该条普通回答，`DELETE` 只取下入口。
- 树状追问走 `/coach`，例如 `{"text":"怎么理解？","branch":{"message_id":24,"parent":0,"focus":"向量"}}`。选段回答改用 `turn_id`。`parent` 为 0 表示原回答，其他值是仅追加的分支数组的一基下标。服务端从本教材加载父回答并核对所选术语；只附最近四个祖先与重新定位的根引文或选段，不传旁支对话，关闭读取和写入工具。分支保存在 `message_details` 或 `pdf_thread_turns.details`，比较原始数据防止覆盖并发更新。界面与路径组织参考 [408 Guided Reader](https://github.com/1433223-afk/408-guided-reader/blob/6aaf04beb7160662fe58e4d3a2d85c5cda3489e7/src/reader_service/assistant/service.py)，Desk 的分支随原回答持久化。
- `internal/agent/runtime.go` 的 `toolTranscript` 为 `/turn` 和 `/coach` 回放实际的 `assistant.tool_calls`、`tool_call_id` 与 `tool` 结果。取证时使用 `tool_choice: auto`，严格模式只剩交付工具时使用 `required`（选段除外）。PDF 每轮最多 75 秒、4 次模型请求、8 次工具调用，每次响应最多 4 个调用。`pdf_access.go` 的规则只约束本次可读范围和直接落笔权限，不替模型决定工具顺序。`pdf_tools.go` 在当前教材内给本轮取到的原文行编号，最多 400 行、24000 字（含邻文和旁注），不发坐标。每行优先发 `markdown`，否则发 `text`。普通重复取材按页码、原文和首尾字形位置复用本轮 ID，`reused` 不再附原文；回查序号、小节标题权限单独处理。选段与回查短语不带整行 Markdown。
- `pdf_task.go` 在首次查书的工具参数里加入 `task`。模型结合本次请求和上下文选 `answer`、`annotate` 或 `annotate_and_explain`，不单独请求分类。只读范围不提供该参数；选段已取证，不经过这次读工具决策。并行读取先整组校验，之后锁定任务。`answer` 不再提供落笔工具，讲解型批注逐条检查 `explanation`。任务不是写入授权：自由提问只生成候选，直接保存需要本轮 `/旁批 ` 前缀或确认凭据。部分参数格式、引用和交付遗漏共用一次纠错机会，越界请求、不可用工具不走参数纠错。
- 教材下的 `GET /outline` 返回可导航标题。`pdf_index.py` 在新教材导入时生成 `.parsed/index.json`，旧教材兼容 `<PDF 路径>.desk-index-v1.json`。Go 按原文件大小和修改时间校验，Python 另核对页数。索引最多缓存 800 万个归一化字符，未缓存页检索时再读。缓存含教材文本，与原 PDF 一同按私有文件处理，不进版本库。旧上传无须重新导入。原 PDF 的书签导航优先；没有书签时采用标题，再降级到页码。`GET /coach/history` 回放本书最近 4 轮普通问答。`message_details` 只附在回复上，保存取材步骤、引用和笔迹 ID，前端用现存笔迹解析链接；不会重放到模型。
- 伴学问题带 `book:true` 或明确要求全书搜索时开放 `get_outline` 和跨章 `search_book`。前者重新核对标题原文和字形，后者在本地对忽略空白、大小写的关键词按出现次数与标题匹配排序，最多返回 10 条、每页至多 2 条，可匹配相邻两行。选段请求不能扩大范围。`view` 为本次页内阅读焦点的比例，服务端按目录解析「本节」。未限定范围时，模型还可据此看到 `reading_focus` 标题并选择 `read_current_section`，无需学生说出「本节」。焦点标题仅供消歧，不是证据。
- `search_book` 只传 `query` 时保留原词搜索；带 `related` 时由模型补充最多三个候选教材术语，`internal/reading/pdf_search.py` 在已授权范围内用中文双字词和英文词计算页级 BM25、标题和当前页加权，再按命中词及邻近关系排序并回查段落原文。最多取 12 个候选页、5 个段落，每段最多 3 行；全书结果每页最多 2 行。这里未使用向量库。普通「问选段」不开放检索。
- 教材下 `GET /study` 列出本书疑问，`POST /study` 用物理页、选段和问题建立疑问卡，`POST /study/:card` 携带 `action` 与 `revision` 操作。`pdf_study` 在 SQLite 按教材和卡片隔离，修订号防止重复作答、旧请求覆盖新记录。`reading.StudyAnchor` 对比 PDF 大小和修改时间并重新核对唯一选段与每行位置。过期卡可删除，不重定向到同页新内容。
- `internal/agent/study.go` 的 `explain`、`teach_back`、`quiz` 是独立学习任务。模型提出检索词，程序按选段所在章取证，再请求讲解、追问或出题。引用须来自本次取材且至少一条来自选段。只附本卡上次讲解和最近两次作答，未答题不返回参考答案。`quiz` 传 `count: 3` 时整组出题，再用同一模型盲答复核。启用 DeepSeek Strict 时由 `study_quiz_protocol.go` 分别限定出题与复核的返回字段。复核时逐项返回符合、不符或存疑；Go 要求恰好一项符合、两项明确不符，再对照出题答案。其他配置仍使用普通 JSON 返回题号对应的选项位置。出题时可用专业知识构造新情境。每题单独校验。模型用 `source_ids` 数组标出 `basis` 依赖的行，至少一行来自选段。服务端逐行核对位置，推导 `explanation` 不得带教材行号。单题格式或出处有误时排除该题，其他合格题继续复核。复核仅发送题干与选项，按题排除无法独立作答或复核答案不一致的题。整组没有合格题时，可在同一超时内复用取材换题并重新复核一次。已通过部分不会被覆盖。模型报告核心前提冲突（`CONFLICT`）或材料不足时直接终止本次出题。`quiz` 字段是首道未答题，`more` 是其余未答题。`answer` 和 `dispute` 用 `number` 指定本组题号，答题在本地判定，作答按时间写入 `attempts`，由 `round` 关联同组题目。旧单题接口仍可省略题数和题号。真实 PDF + 模拟模型测试：`DESK_PDF_PYTHON="$PWD/.venv/bin/python" go test ./internal/api -run TestStudyRoundTrip`。
- `/coach` 默认返回 JSON；声明 `Accept: application/x-ndjson` 时如有已执行步骤，依次发送 `step`，末行是 `reply` 或 `error`（附 `status`）；没有步骤时仍用普通 JSON。不传模型内部推理。指定范围的证据、引用或圈画讲解有遗漏时，符合条件的请求可在同一预算内纠正一次，不另开一轮任务。
- PDF 的读取工具是 `get_current_page`、`read_toc`、`get_outline`、`read_chapter`、`read_section`、`read_current_section`、`search_book`、`recall_sources`、`get_annotations`。`ink_page.py` 通过 `pdf_index.py` 识别的编号书签或大字号标题定位当前章或指定的连续 1–5 章，每章抽取至多 12 行标题、16 行正文。关键词可跨相邻行匹配，不限于摘句；没有当前章映射时仅搜索当前页。印刷目录从当前及附近页、文件开头 12 页找标题，从目录首页起最多看 5 页，每章最多 1 条章标题和 20 条节标题。明确限定目录章节时找不到就报错，不改画正文。
- `read_section` 有两个入口：学生给出 `3.2`、「第三章第二节」或「本节」等正文地址时，模型无须传小节编号，只能读取指定小节。单独出现的 `3.2` 不要求配合教学动词，标为 `section_candidate`，模型根据语义选择查该节、直接回答数值问题或澄清；选择查书时仍按目录及原文字形核验。模型也可用上一步目录或检索结果中带 `section` 的标题行 `heading_id` 细读其中一节。按已定位的章节范围和大于正文主字号的编号标题取原文，支持同一页中途起止；找不到可靠边界、超过跨度或本轮取材预算则停止，不用当前页冒充小节。不能保证所有版式、末章末节或更深层级都能定位。
- 模型回答的 `[[行号]]` 由后端转换为编号出处，并校验原文字形。`annotate_pdf` 校验通过后结束任务，必须使用本轮已取证行，先整体验证，后按页分组保存，无额外模型总结。取证不超过 80 行时，工具参数列出全部可选行号。纠错机会用完后仍有越界行号，只能排除这些条目、重新校验其余条目并明确提示排除数量。剩余条目也必须先预览、点击确认，`/旁批` 不豁免。没有有效条目或其余条目无法核对时不写入。每条标记的 `explanation` 用于聊天讲解，跟随核验通过的原句排序，不作为页边短注 `note` 存储。对未明确授权的候选标记，3 分钟内向同一教材和原页提交 `{"confirm":"返回的凭据"}`，不再调用模型。新问题、服务重启会使确认失效。独立旁批或伴学的最近一组笔迹，以及伴学上次引用的原文按教材分开存于 `pdf_references`，后续按索引回查原文和位置。普通聊天与相关写入在同一 SQLite 事务提交。`go test ./internal/api -run TestPDFCoach` 使用模拟模型和本地提取桩。
- 旁批 API 前缀同为 `/api/subjects/:id/materials/:material`。`GET /ink` 读取全部笔迹，`DELETE /ink/:batch` 撤销一组。`POST /pages/:page/ink` 接收 `{"preview":true}` 本地试笔或 `{"instruction":"圈出关键词"}` 正式指令。`internal/api/pdf_ink.go` 经 `withPDF` 核对归属，`reading.Document.InkLines` 优先读取这一页的字符坐标缓存，旧教材也能使用。试笔不保存、不调用模型。
- `internal/agent/ink.go` 嵌入 `skills/pdf-ink.md`，向模型发送指令和编号文本行，不带坐标、历史或工具。可选的 `selection` 最多 600 字。`reading.SelectInkLines` 忽略空白差异，核对选段在原页唯一出现，再按原始字符裁出文本及坐标。核对失败返回 422，不提交模型。限定最多 320 行、共 16000 字。程序校验返回的行号、唯一引文、颜色和标记种类；只把已定位的结果成组写入 `pdf_ink`。前端 `pdf-ink.js` 管提交、隐藏与撤销，`pen-strokes.js` 用归一化坐标画独立 SVG，不改原 PDF。

[教材处理与章节进度设计](../Desk_教材处理与章节进度设计.txt)还规划了将解析结果映射到章节、允许手动修正、动态上架，以及按章检索；进度目标是按「用户 × 科目 × 章节」保存独立页码。现有按教材的页级位置与按科目的最近章节独立，不区分用户。

## 模型配置和连接测试

- `cmd/desk/main.go` 在启动时选定模型。提供 `LLM_BASE_URL` 或 `LLM_MODEL` 时沿用通用配置，密钥只取 `LLM_API_KEY`。否则按 `DEEPSEEK_API_KEY`、`os.UserConfigDir()/desk/deepseek.key` 顺序取密钥，默认请求 `https://api.deepseek.com/chat/completions`。官方 DeepSeek 的 PDF 伴学有工具时默认请求 `https://api.deepseek.com/beta/chat/completions` 并逐个声明 `strict: true`，`DESK_PDF_STRICT=0` 可禁用自动切换。自定义第三方地址不改写。模型默认 `deepseek-flash`，可用 `DEEPSEEK_MODEL` 覆盖。未配置则进入演示模式。在 Linux 上可运行 `bash scripts/set-deepseek-key.sh` 将密钥保存到项目外的用户配置目录，随后重启后端。
- `internal/agent/provider.go` 对 DeepSeek 官方地址关闭[思考模式](https://api-docs.deepseek.com/zh-cn/guides/thinking_mode/)，因为现有工具循环不保存和回传推理字段。其他兼容接口不带此参数。
- `POST /api/tutor/test` 不需要科目或请求体。`internal/api/tutor_connection.go` 使用同源检查和 8 秒超时，`Tutor.CheckConnection` 只发一个固定短问题，最多输出 16 个 token，不启用工具、不保存记录。真实请求可能收费。收到非空回答返回 `200` 与 `ok`、`duration_ms`；未配置返回 `503`，超时 `504`，其他上游失败 `502`，不回显上游响应体。用 `go test ./internal/api -run TestTutorConnection` 在模拟服务上验证。

## 基础 Agent Runtime

启动已有服务（`go run ./cmd/desk`），可以单独验证一轮带章节的提问：

```bash
curl -sS http://127.0.0.1:8080/api/subjects/os/turn \
  -H 'Content-Type: application/json' \
  -d '{"chapter":3,"selection":"让 CPU 在多个进程之间切换。"}'
```

- `chapter` 是数据库中的章节顺序，从 1 开始；服务端核对所属科目并取章节标题。当前上下文不包含整章课文。
- `selection` 可选，最多 2000 字；提供该字段时必须指定章节。没有 `text` 时默认请教练讲解选段。也可只传 `text`，沿用科目问答。
- 配置 DeepSeek 或其他兼容模型后走模型接口；未配置时是明确标注的本地演示。配置模型后，科目及章节上下文与选段会一并送给模型服务。SQLite 保存提问与回答，不单独保存选段；如果模型在回答中复述选段，复述内容会随回答保存。
- 打开或翻阅 PDF、划选、回放问答便签都不调用模型。正式提交 PDF 问答、旁批、疑问卡讲解、追问或出题才发送上述范围的文字，不自动带上个人便签。可点击出处的文字和位置由程序核验，不能保证解释本身正确。选择题支持参考答案比对，未经确认不创建长期记忆或复习提醒。
- `POST /study/:card` 的 `remember` 保存或修正 1–160 字学生确认的记忆，`forget` 清空记忆。`pdf_study` 的卡片 JSON 保留同一修订号保护；`ReviewPlan` 从作答时间和结果计算提取时的书内提醒，不单独写掌握度。争议题排除，解决或教材换版暂停。
- 普通 `/coach` 可传 `memory_id`，省略为关闭，正数指定本书卡片，0 允许自动匹配。`internal/memory/relevance.go` 按中文双字词、拉丁文字术语重合度打分，先查问题与焦点标题，未命中可用本轮已获准的工具结果再查。最多附一条有效记录，含提示语和最近非争议作答情况（最后一次有争议则仅提示语），不带整卡历史或待答题答案，不新增模型调用。`memory_ref` 只存卡 ID、页码与修订号；未复用同一修订的记忆时，不把对应个性化回信自动送入下一轮上下文。记忆不是可引用的正文，不扩大查书或写入权限。
