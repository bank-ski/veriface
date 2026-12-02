# 人脸模型

本目录存放人脸核验服务使用的三个 ONNX 模型，均随仓库分发。

| 文件 | 用途 | 大小 | 许可证 |
| --- | --- | --- | --- |
| `face_detection_yunet_2023mar.onnx` | 人脸检测（YuNet）、5 点关键点 | 227 KB | MIT |
| `face_recognition_sface_2021dec.onnx` | 128 维人脸特征（SFace） | 37 MB | Apache-2.0 |
| `2.7_80x80_MiniFASNetV2.onnx` | 静默活体（MiniFASNetV2） | 1.7 MB | Apache-2.0 |

## 来源

- YuNet、SFace：[OpenCV Model Zoo](https://github.com/opencv/opencv_zoo)
- MiniFASNetV2：[Silent-Face-Anti-Spoofing](https://github.com/minivision-ai/Silent-Face-Anti-Spoofing) 的
  `2.7_80x80_MiniFASNetV2` 权重导出的 ONNX

## SHA-256

```
8f2383e4dd3cfbb4553ea8718107fc0423210dc964f9f4280604804ed2552fa4  face_detection_yunet_2023mar.onnx
0ba9fbfa01b5270c96627c4ef784da859931e02f04419c829e83484087c34e79  face_recognition_sface_2021dec.onnx
0cbe5caec95c31de9d2ef845cb85407d76aecd1b6a2c0e343f7d35306bfbccb8  2.7_80x80_MiniFASNetV2.onnx
```

`cmd/face-server` 启动时会核对以上摘要，不匹配直接退出（`-skip-model-check` 可跳过）。

## 合规

三个模型均可免费商用，分发时须保留原始版权与许可声明。模型文件不含人脸数据。

## 更换模型

文件名固定，替换后需同步更新摘要与 `internal/core/face/engine.go` 中的 `modelVersion`；
特征分布改变后，旧档案的相似度阈值需要重新校准。
