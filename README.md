# Desk

Desk 是一款在本地运行的 PDF 教材阅读器。选中原文向 AI 提问，问答会以便签的形式留在页边。再打开这本书时，可以从上次读到的地方继续，也可以点开便签接着问。

点「段落拆解」可以把一页或一段原文整理为主题和编号要点，指向要点即可对照原文和讲解。选中回答里的不同术语，可以分别追问，随时回到原来的对话。AI 批注可以预览、隐藏或撤销，不会改动原 PDF。

## 运行

需要 Go 1.25+、Node.js 22.12+ 和 Python 3（建议 3.13）。

在项目根目录安装依赖并启动后端。

```sh
python3 -m venv .venv
.venv/bin/pip install -r requirements-pdf.txt
go run ./cmd/desk
```

另开一个终端，在同一目录启动前端。

```sh
npm ci
npm run dev
```

打开终端显示的地址，点击书架上的「导入教材」。翻几页后关书再打开，检查能否回到刚才的页码。导入和阅读无需密钥，段落拆解、AI 问答和旁批需要[配置模型](docs/architecture.md#模型配置和连接测试)。

## 致谢

[段落拆解](docs/chapter-desk.md#段落拆解)的要点、主题与原文联动参考了 [Vibero](https://github.com/chenyu-xjtu/Vibero) 的非线性阅读演示，由 Desk 的 PDF.js 阅读器和本地原文定位实现。

感谢 [DEsk](https://github.com/fyzugx/DEsk) 项目。Desk 的书桌、书架和纸窗改编自其源码和网页试玩素材。详见[改动说明](docs/assets.md)和 [MIT 许可证](public/licenses/DEsk-MIT.txt)。
