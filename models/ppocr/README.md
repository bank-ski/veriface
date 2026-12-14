# PP-OCR 模型

本目录存放 ONNX OCR 引擎的默认模型（权重文件已被 `.gitignore` 排除，不入库，须按下方来源单独下载）。默认组合为 PP-OCRv6 medium 检测/识别 + PP-LCNet 文档方向分类 + PP-OCR 行方向分类：

| 文件 | 用途 | 大小 | SHA-256 |
| --- | --- | --- | --- |
| `PP-OCRv6_medium_det.onnx` | 文本检测（PP-OCRv6 medium） | 59 MiB | `eb13b44b25bb36f89528b68720af8a61d9cf381176107f465db1757b65d086e1` |
| `ppocrv6_medium_rec.onnx` | 文本识别（PP-OCRv6 medium） | 73 MiB | `9c09abf0957f7968c7586464b7397b84ad2387a0497a351af40e9acc71b673ba` |
| `ppocrv6_dict.txt` | v6 识别字典（18708 行） | 73 KiB | `b5f2bfe2bdd9448429e3e82b51c789775d9b42f2403d082b00662eb77e401c5d` |
| `doc_ori.onnx` | 文档方向分类（0/90/180/270） | 6.5 MiB | `af9a0a4f317ff0709ce752067807f819cb15d883f8ecad89f28df1c6ee2d9c92` |
| `ch_ppocr_mobile_v2.0_cls_mobile.onnx` | 文本行方向分类（0/180） | 572 KiB | `e47acedf663230f8863ff1ab0e64dd2d82b838fceb5957146dab185a89d6215c` |

## 一键下载

在仓库根目录执行：

```bash
mkdir -p models/ppocr

# PP-OCRv6 medium 检测；官方发布文件名为 inference.onnx
curl -fL --retry 3 -o models/ppocr/PP-OCRv6_medium_det.onnx \
  https://huggingface.co/PaddlePaddle/PP-OCRv6_medium_det_onnx/resolve/main/inference.onnx

# PP-OCRv6 medium 识别；官方发布文件名为 inference.onnx
curl -fL --retry 3 -o models/ppocr/ppocrv6_medium_rec.onnx \
  https://huggingface.co/PaddlePaddle/PP-OCRv6_medium_rec_onnx/resolve/main/inference.onnx

# 文档方向分类；官方发布文件名为 inference.onnx
curl -fL --retry 3 -o models/ppocr/doc_ori.onnx \
  https://huggingface.co/PaddlePaddle/PP-LCNet_x1_0_doc_ori_onnx/resolve/main/inference.onnx

# 行方向分类；RapidOCR 镜像自 PaddleOCR v1 mobile cls，下载后按本目录文件名保存
curl -fL --retry 3 -o models/ppocr/ch_ppocr_mobile_v2.0_cls_mobile.onnx \
  https://huggingface.co/SWHL/RapidOCR/resolve/main/PP-OCRv1/ch_ppocr_mobile_v2.0_cls_infer.onnx

# v6 识别字典；固定到当前校验通过的提交
curl -fL --retry 3 -o models/ppocr/ppocrv6_dict.txt \
  https://raw.githubusercontent.com/PaddlePaddle/PaddleOCR/b03f46425e8ff4442b268ce449e3eef758146cd4/ppocr/utils/dict/ppocrv6_dict.txt
```

## 校验

```bash
cd models/ppocr
shasum -a 256 -c <<'EOF'
eb13b44b25bb36f89528b68720af8a61d9cf381176107f465db1757b65d086e1  PP-OCRv6_medium_det.onnx
9c09abf0957f7968c7586464b7397b84ad2387a0497a351af40e9acc71b673ba  ppocrv6_medium_rec.onnx
b5f2bfe2bdd9448429e3e82b51c789775d9b42f2403d082b00662eb77e401c5d  ppocrv6_dict.txt
af9a0a4f317ff0709ce752067807f819cb15d883f8ecad89f28df1c6ee2d9c92  doc_ori.onnx
e47acedf663230f8863ff1ab0e64dd2d82b838fceb5957146dab185a89d6215c  ch_ppocr_mobile_v2.0_cls_mobile.onnx
EOF
```

## 说明

- 检测、识别、文档方向模型来自 PaddlePaddle 官方 HuggingFace ONNX 发布（Apache-2.0）；行方向分类来自 RapidOCR 转存的 PaddleOCR v1 mobile cls。
- `ppocrv6_dict.txt` 必须与 `ppocrv6_medium_rec.onnx` 配套；更换识别模型时，按其 `inference.yml` 的 `PostProcess.character_dict` 重新导出字典，并同步更新 `ValidateRecDictionary` 期望。
- `doc_ori.onnx` 缺失时服务会告警并退化为启发式方向投票；生产与评测应保留。
- `PP-OCRv6_medium_det.onnx` 为当前默认检测模型；`ch_PP-OCRv4_det_mobile.onnx` 仅用于历史 A/B，不是启动必需文件。
- 模型文件较大，禁止提交到版本库；ONNX 引擎镜像构建时会从本目录 `COPY` 模型，构建机须提前准备。
