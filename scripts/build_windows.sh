#!/usr/bin/env bash
# 构建 Windows 分发包：单文件 cq.exe（poppler 已内嵌，首次转换 PDF 时自动释放）。
# 用法：scripts/build_windows.sh [poppler zip 路径]
#   不带参数时优先复用 dist/poppler/bin 与 dist/Release-26.09.0-0.zip 缓存；
#   均不存在时尝试下载官方发行包（oschwartz10612/poppler-windows v26.09.0-0），
#   网络不通时可手动下载 zip 后作为参数传入。
set -e
cd "$(dirname "$0")/.."
mkdir -p dist

# go 不在 PATH 时尝试本机安装位置（~/.local/go）；默认代理超时时改用国内镜像
if ! command -v go >/dev/null 2>&1; then
  export PATH="$HOME/.local/go/bin:$PATH"
fi
if [ -z "$GOPROXY" ]; then
  export GOPROXY="https://goproxy.cn,https://proxy.golang.org,direct"
fi

# ---- 第一步：poppler 就位（下载/解压）----
POPPLER_ZIP="${1:-dist/Release-26.09.0-0.zip}"
PT_EXE="dist/poppler/bin/pdftotext.exe"
if [ ! -f "$PT_EXE" ]; then
  if [ ! -f "$POPPLER_ZIP" ]; then
    echo "下载 poppler Windows 发行包…"
    curl -fsSL "https://github.com/oschwartz10612/poppler-windows/releases/download/v26.09.0-0/Release-26.09.0-0.zip" \
      -o "$POPPLER_ZIP" || { echo "✗ poppler 下载失败：请手动下载后作为参数传入（见 README 分发说明）"; }
  fi
  if [ -f "$POPPLER_ZIP" ]; then
    rm -rf dist/poppler_extract && mkdir -p dist/poppler_extract
    (cd dist/poppler_extract && unzip -q "../$(basename "$POPPLER_ZIP")")
    PT_SRC=$(find dist/poppler_extract -name pdftotext.exe | head -1)
    if [ -n "$PT_SRC" ]; then
      mkdir -p dist/poppler/bin
      cp "$PT_SRC" dist/poppler/bin/
      SRC_BIN_DIR=$(dirname "$PT_SRC")
      cp "$SRC_BIN_DIR"/*.dll dist/poppler/bin/ 2>/dev/null || true
      echo "✓ poppler/bin/pdftotext.exe 就位"
    fi
  fi
fi

# ---- 第二步：poppler 打包为 zip 供内嵌（比散文件内嵌体积约减半）----
EMBED_TAGS=""
if [ -f "$PT_EXE" ]; then
  (cd internal/extract && rm -f poppler_embedded.zip && zip -q -j poppler_embedded.zip ../../dist/poppler/bin/*)
  EMBED_TAGS="-tags embedpoppler"
  echo "✓ poppler 将内嵌进 exe（单文件分发）"
else
  echo "⚠ poppler 未就位，exe 将不含内嵌组件（PDF 转换需随附 poppler 文件夹）"
fi

# ---- 第三步：SMTP 凭据注入（build_credentials.env，gitignored）----
LDFLAGS="-s -w"
if [ -f build_credentials.env ]; then
  # shellcheck disable=SC1091
  source build_credentials.env
  LDFLAGS="$LDFLAGS -X 'github.com/Ta0L1n9X1a0/chanquan-go/internal/mailer.smtpFrom=$SMTP_FROM'"
  LDFLAGS="$LDFLAGS -X 'github.com/Ta0L1n9X1a0/chanquan-go/internal/mailer.smtpPass=$SMTP_PASS'"
  LDFLAGS="$LDFLAGS -X 'github.com/Ta0L1n9X1a0/chanquan-go/internal/mailer.smtpTo=$SMTP_TO'"
  echo "✓ SMTP 凭据已注入（来源：build_credentials.env，不入库）"
fi

# ---- 第四步：构建（分发版为 GUI：内嵌 WebView2 应用窗口，无控制台）----
GOOS=windows GOARCH=amd64 go build -trimpath $EMBED_TAGS \
  -ldflags "$LDFLAGS -H=windowsgui" -o dist/cq.exe ./cmd/cqgui
echo "✓ cq.exe 构建完成（GUI 窗口版；开发者 CLI 用 go build ./cmd/cq 自行构建）"

cat > dist/使用说明.txt <<'TXT'
产权请示生产工具（Go 版）使用说明
====================================

【快速开始】
1. 双击 cq.exe 直接打开应用窗口（界面内置，无需浏览器；数据不出本机）
2. 首次使用：点顶部"配置"页签，完成组织配置向导
3. 转换：选文件（可多选批量）→ 解析并核对 → 采纳/修改 → 生成 docx
4. 起草：从零填写企业信息（名称可一键带出）→ 生成 docx

【扫描件 OCR】
扫描版 PDF 需要 OCR Token：注册 PaddleOCR 开放平台（免费），
在"配置"页签粘贴 Token 即可；纯文字 PDF 和 docx 不需要。

【注意事项】
- 本程序已内置 PDF 转换组件，无需单独安装 poppler；
  首次转换 PDF 时会自动释放内置组件（约需几秒，仅执行一次）
- 程序是独立应用窗口：最小化即可后台保留，关闭窗口=退出程序
- 反馈：程序"反馈"页签提交（也可发送邮件至作者邮箱）

【常见问题】
- 双击无反应：若弹出错误提示框会写明原因；截图后发到反馈页签即可
- 再次双击：不会重复启动第二个程序，会直接打开已有界面窗口
- 默认端口被其他软件占用时程序会自动换端口启动，界面内容不受影响
- 老系统提示缺 WebView2：程序会自动改用浏览器打开同一界面，
  如需窗口模式可安装微软 Evergreen WebView2 Runtime
- 扫描件识别失败：检查 OCR Token；网络受限环境请使用 docx 或文字版 PDF
TXT
(cd dist && rm -f chanquan-tool-win64.zip chanquan-tool-win64.zip.sha256)
# 用 Python zipfile 打包：文件名以 UTF-8 标记写入，Windows 资源管理器显示正常
# （zip CLI 对 UTF-8 文件名会写入 cp437 导致乱码）
python3 - <<'PY'
import zipfile, os
os.chdir('dist')
with zipfile.ZipFile('chanquan-tool-win64.zip', 'w', zipfile.ZIP_DEFLATED) as z:
    z.write('cq.exe')
    z.write('使用说明.txt')
PY
echo "✓ 分发包：dist/chanquan-tool-win64.zip"

# SHA256 校验和（下载方核对：certutil -hashfile 文件 SHA256）
python3 - <<'PY'
import hashlib
h = hashlib.sha256(open('dist/chanquan-tool-win64.zip', 'rb').read()).hexdigest()
open('dist/chanquan-tool-win64.zip.sha256', 'w').write(h + '  chanquan-tool-win64.zip\n')
print('SHA256:', h)
PY
