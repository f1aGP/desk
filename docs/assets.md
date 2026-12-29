# DEsk 素材与源码适配

- `src/binder/paper-window.js` 使用上游试玩的编辑器卷角图集 `public/tryit/zh/sheets/editor-{curl,max-curl}.webp` 及 `src/vendor/zh-manifest.js` 的帧坐标。外框对照 [DEsk 的 `desk_draw_window_mount`](https://github.com/fyzugx/DEsk/blob/52733feb6491fb035d8865a7ffb789064edca6e1/src/draw.c#L13724) 和 [纸边尺寸](https://github.com/fyzugx/DEsk/blob/52733feb6491fb035d8865a7ffb789064edca6e1/include/desk.h#L792)：桌面顶部 12px、其余三边 8px，纸面不再另印书名。网页窄屏缩小纸边，卷角静止时选用 33px 帧以盖住阅读器一角。`src/binder/paper-motion.js` 按试玩清单的折叠、揉纸和抛出时长实现网页动画：裁切当前阅读窗并依次翻转纸背，四折后落在实际纸包位置；关闭时用 Canvas 三角网格模拟褶皱，收成纸团后旋转抛出。未使用带有 Mousepad 标题和正文的折叠、丢弃图集。
- 阅读器侧栏的通高布局、44px 工具栏和 80px 书卡对照 [Readest 的 `SideBar`、`Header`、`BookCard`、`TabNavigation`](https://github.com/readest/readest/tree/33623437f163ab4276ea60382b31586ee934224a/apps/readest-app/src/app/reader/components/sidebar) 和 [Readest 的批注截图](https://github.com/readest/readest/blob/33623437f163ab4276ea60382b31586ee934224a/data/screenshots/annotations.png)，不使用截图作素材，也不打包 Readest 应用代码。Inter Variable 正体和斜体取自[同版本 Readest 字体目录](https://github.com/readest/readest/tree/33623437f163ab4276ea60382b31586ee934224a/apps/readest-app/public/fonts)，示例讲义使用 Readest 默认正文衬线族 Bitter（Google Fonts v42，拉丁字集）。字体许可证：[Inter OFL](../public/licenses/Inter-OFL.txt)、[Bitter OFL](../public/licenses/Bitter-OFL.txt)。Agent 页签用 [GitHub Octicons](https://github.com/primer/octicons/blob/3f36397ea8dc694ec2e5f10440a8a1baa19acaa7/icons/mark-github-16.svg) 的图标，[MIT 许可](../public/licenses/Octicons-MIT.txt)。

- [官方试玩固定版本](https://github.com/fyzugx/DEsk/tree/f51698a6f3c8d15b9e8a4ffb48d4d44e01039a93)：`src/vendor/tryit.js` 取自 `index.html` 的 Try it 段，资源清单取自 `tryit/common/common.js` 和 `tryit/zh/desk.js`。保留原版纸窗、抽屉与控制面板操作。书架由独立画布绘制，资源清单已移除未使用的书架转场帧、信箱与信件素材、英文钟面和按键。
- `public/tryit/common/room.webp`、`public/tryit/zh/view-shelf.webp`、`public/tryit/common/film-console.webp` 是修过的原绘图。书架恢复原渲染的文件册轮廓，去掉信箱及原标签文字；右侧索引册改用同类纸牌。`shelf-empties.webp` 由木纹采样生成，只用于遮住被取下的册子。收藏夹编号 01–10 由 Canvas 在原纸牌位置绘制，坐标在 `src/binder/binder-slots.json`。`src/desk/shelf-widgets.js` 对书架画布及点击区应用同一透视变换，减弱原图的俯视收束；没有替换原有材质或另建 3D 场景。
- [原生项目固定版本](https://github.com/fyzugx/DEsk/blob/afa666c19d8ddb832affd5856fc4553d5ef9f8be/src/draw.c)：`src/vendor/binder-motion.js` 移植 `op_ease`、`op_pose_at` 的分段时序，以及 `binder_angle`、`binder_settle`、`binder_fade`。该移植用于书架上的单环目录册。阅读器不再使用卷页效果。
- `src/assets/leather-grain.webp` 来自官方试玩的 `art/tex/leather-grain.webp`。`calendar-frame.webp` 裁自原生仓库 `docs/screenshots/calendar.jpg`；`paper.png` 由 `draw.c` 的 `paper_tile_make` 移植生成，可用 `python3 scripts/make-paper.py` 重建。双页阅读器使用素色纸面，不调用这些纹理。

`public/tryit/zh/shelf-no-memo.webp` 是从原书架右侧空木面裁出的透明补片，用于盖住原图左侧的便签本；并未改写原图。阅读器 `src/lesson/sticky-notes.js` 和 `.css` 参考 [DEsk `draw.c` 的 `STICK_RGB`、`stick_paper`、`agd_pad` 与揭纸插值](https://github.com/fyzugx/DEsk/blob/52733feb6491fb035d8865a7ffb789064edca6e1/src/draw.c#L39210) 和 [wm.c 的 340 ms 时长](https://github.com/fyzugx/DEsk/blob/52733feb6491fb035d8865a7ffb789064edca6e1/src/wm.c#L7010)。网页用 CSS 纸叠、折角与 Web Animations 实现从 −0.20 弧度落平的三次缓出；侧栏只保留六色纸签用于筛选，点 PDF 页边纸签时直接在原页展开对话。减少动态效果时跳过展开动画。

DEsk 的 [MIT 许可](../public/licenses/DEsk-MIT.txt) 随构建发布。`catalog/courses.json` 的章节是项目编排的演示目录，不是某版教材的原书目录。书脊编号对应的 PDF 列表从 Go API 读取。

收藏夹目录沿用 `0b9c5a3` 的单环目录册移植。对照上游 [binder_boards_paint](https://github.com/fyzugx/DEsk/blob/52733feb6491fb035d8865a7ffb789064edca6e1/src/draw.c#L20887) 和 [desk_draw_app_sheet](https://github.com/fyzugx/DEsk/blob/52733feb6491fb035d8865a7ffb789064edca6e1/src/draw.c#L16257) 调整皮面明暗、压印标题、数量和右页排印。网页另加可点击的文件索引纸，应用图标位置改印文件序号。`src/binder/chapter-noteshelf.js` 复用 `binder-motion.js` 的取册、开合和纸页转角；选择文件后进入阅读器；右侧继续显示教材，伴学在左侧单独切换。

## 手写字体

PDF 页边旁注使用 [Long Cang](https://github.com/google/fonts/tree/main/ofl/longcang)（[OFL 1.1](../public/licenses/LongCang-OFL.txt)），本地 WOFF2 在显示旁批时加载。用 `fonttools ttLib.woff2 compress LongCang-Regular.ttf -o src/assets/LongCang.woff2` 转换。`src/lesson/pen-strokes.js` 按原文位置生成 SVG，逐字微调角度、字号和基线；手写效果并非复刻某个人的笔迹。PDF.js 的字库、CMap、WASM、ICC 与许可由 `vite.config.js` 从 `pdfjs-dist` 发布到 `pdf-assets/`。

书脊和目录册使用[小赖字体 v3.126](https://github.com/lxgw/kose-font/releases/tag/v3.126) 的本地 WOFF2 子集。收藏夹内文件名中的额外字符由系统字体补齐。保留上游 [OFL 1.1 及署名](../public/licenses/Xiaolai-OFL.txt)。

下载对应版本的 `Xiaolai-Regular.ttf`，安装 Python 的 `fonttools` 和 `brotli` 后，运行 `python scripts/subset-handwriting.py /路径/Xiaolai-Regular.ttf` 重建。新增科目或章节后也可用此命令更新界面子集。

## 重建书架底图

将上游的 `common/room.webp`、`zh/view-shelf.webp` 与 `common/film-console.webp` 原图按相对路径放进临时目录，然后运行（需要 Pillow 和 NumPy）：

```bash
python scripts/clean-room.py 原图目录 public/tryit
```
