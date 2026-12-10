# 人脸模型

本目录存放人脸核验使用的三个 ONNX 模型（权重文件已被 `.gitignore` 排除，不入库，须按下方来源单独下载）。

| 文件 | 用途 | 大小 | 许可证 |
| --- | --- | --- | --- |
| `face_detection_yunet_2023mar.onnx` | 人脸检测（YuNet）与 5 点关键点 | 227 KB | MIT |
| `face_recognition_sface_2021dec.onnx` | 128 维人脸特征（SFace） | 37 MB | Apache-2.0 |
| `2.7_80x80_MiniFASNetV2.onnx` | 静默活体（MiniFASNetV2） | 1.7 MB | Apache-2.0 |

## 来源

- YuNet、SFace：[OpenCV Model Zoo](https://github.com/opencv/opencv_zoo)
- MiniFASNetV2：[Silent-Face-Anti-Spoofing](https://github.com/minivision-ai/Silent-Face-Anti-Spoofing) 的 `2.7_80x80_MiniFASNetV2` 导出 ONNX

## SHA-256

```text
8f2383e4dd3cfbb4553ea8718107fc0423210dc964f9f4280604804ed2552fa4  face_detection_yunet_2023mar.onnx
0ba9fbfa01b5270c96627c4ef784da859931e02f04419c829e83484087c34e79  face_recognition_sface_2021dec.onnx
0cbe5caec95c31de9d2ef845cb85407d76aecd1b6a2c0e343f7d35306bfbccb8  2.7_80x80_MiniFASNetV2.onnx
```

- `face-server` 和 `udpay` 启动时通过同一个核心引擎校验上述摘要，校验通过后加载模型；
- `face-server` 本地调试可使用 `-skip-model-check`，模型输入输出仍须符合引擎契约。

## 许可与替换

- 三个模型均允许免费商用，分发须保留原始版权与许可声明；
- 替换模型须同步更新文件名校验摘要、`internal/core/face/engine.go` 中的 `modelVersion` 与比对/活体阈值。
