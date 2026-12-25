# doc-ori 方向分类模型

本目录存放 OCR 方向归一使用的文档方向分类模型（权重文件已被 `.gitignore` 排除，不入库，须按下方来源单独下载）：

| 文件 | 用途 | 大小 | SHA-256 |
| --- | --- | --- | --- |
| `doc_ori.onnx` | 文档方向分类（0/90/180/270） | 6.5 MiB | `af9a0a4f317ff0709ce752067807f819cb15d883f8ecad89f28df1c6ee2d9c92` |

## 一键下载

在仓库根目录执行：

```bash
mkdir -p models/ppocr

# 文档方向分类；官方发布文件名为 inference.onnx
curl -fL --retry 3 -o models/ppocr/doc_ori.onnx \
  https://huggingface.co/PaddlePaddle/PP-LCNet_x1_0_doc_ori_onnx/resolve/main/inference.onnx
```

## 校验

```bash
cd models/ppocr
shasum -a 256 -c <<'EOF'
af9a0a4f317ff0709ce752067807f819cb15d883f8ecad89f28df1c6ee2d9c92  doc_ori.onnx
EOF
```

## 说明

- 模型来自 PaddlePaddle 官方 HuggingFace ONNX 发布（Apache-2.0）。
- `doc_ori.onnx` 缺失时服务会告警并按 0° 原图继续；生产应保留。
- 模型文件禁止提交到版本库。
