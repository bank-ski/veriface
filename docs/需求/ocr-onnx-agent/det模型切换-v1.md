# det 模型统一到 PP-OCRv6（切换记录）

评测日期为 2026-12-13。背景：rec 已默认 PP-OCRv6_medium（此前拍板），det 仍为
PP-OCRv4_det_mobile，两代混用；本次确认 det 也统一到 v6，并做参数调优。

## 模型与获取

- 选择 `PP-OCRv6_medium_det`：官方 v6 det 三档（tiny/small/medium）中精度最高
  档（内部集 Hmean 86.2，官方 API 默认档，PPLCNetV4 + RepLKFPN，59.4MB）。
  v6 系列无 server/mobile 命名，对应关系为 medium/small/tiny。
- 来源：HuggingFace `PaddlePaddle/PP-OCRv6_medium_det_onnx`（官方发布，Apache-2.0，
  现成 ONNX 免转换；BOS 直连在本网络不可用）。
- IO 契约：输入 `x [N,3,H,W]`（H/W 动态），输出概率图 `[N,1,H,W]`，opset 14，
  与现有 `pipeline.Detect` 的形状校验完全兼容；归一化 mean/std/1/255 与现有
  代码一致。

## 官方口径核对

| 项 | 官方 v6 yml | 切换前现行 | 结论 |
| --- | --- | --- | --- |
| DB thresh | 0.2 | 0.3 | 实测官方值更差（见下） |
| DB box_thresh | 0.45 | 0.5 | 同上 |
| DB unclip_ratio | 1.4 | 1.6 | 同上 |
| 归一化 | 0.485/0.456/0.406，std 0.229/0.224/0.225 | 相同 | 无需改 |
| 缩放 | FAQ 建议 limit min:960（放大小图） | max:1280（仅缩小） | 实测零差异，保持 max |

官方 DetResizeForTest/DBPostProcess 的 None 表示用模型内置默认；`min:960`
为 FAQ 推荐的 CPU 口径（短边不足 960 等比放大）。`Detect` 已实现 `LimitType`
两语义，本集样本（最短边 720）放大后结果逐字节不变，故不采用。

## 对照与调优（90 份 = CIN 30 / RG 30 / CNH 30，同清单同真值，顺序执行）

| 组 | 模型 | 参数（thresh/box/unclip） | 姓名合计 | 证件号 | CPF 校验过 | 校验通过 | 批耗时 |
| --- | --- | --- | ---: | ---: | ---: | ---: | ---: |
| A1 | v4 mobile（旧默认） | 0.3/0.5/1.6 | 77/90 | 66/90 | 79/80 | 21/90 | 3m11s |
| B1 | v6 medium | 0.2/0.45/1.4（官方） | 79/90 | 66/90 | 79/80 | 27/90 | 3m54s |
| B2 | v6 medium | 官方 + limit min:960 | 79/90 | 66/90 | 79/80 | 27/90 | 3m52s |
| **P1** | **v6 medium** | **0.3/0.5/1.6（沿用现行）** | **80/90** | 66/90 | 79/80 | **30/90** | 4m24s |
| P2 | v6 medium | 0.2/0.45/1.6 | 78/90 | 66/90 | 80/80 | 26/90 | 4m16s |
| P3 | v6 medium | 0.25/0.5/1.5 | 81/90 | 65/90 | 79/79 | 29/90 | 4m12s |
| P4 | v6 medium | 0.2/0.5/1.4 | 79/90 | 66/90 | 79/80 | 27/90 | 4m3s |
| P5 | v6 medium | 官方 + max:1600 | 80/90 | 66/90 | 79/80 | 27/90 | 5m1s |

分组依据与真值口径同[整图 OCR A/B](整图OCR锚点评测-v1.md)；本次清单 CNH 有
30 份有真值样本（此前评测为 12 份），故分母为 90。A/B 仅横向可比，不与旧
72 份口径混比。

## 结论（P1）

- 切换内容：`models.go` 默认 det 改 `PP-OCRv6_medium_det.onnx`；
  `DefaultDetOptions()` 参数**保持 0.3/0.5/1.6**（实测最优，官方参数反超 3 份）；
  缩放保持 max/1280。
- 相对旧默认（A1）：面板校验通过 +9/90（21→30），CNH 姓名 +3（18→21），
  CIN 姓名 30/30 全中，证件号/CPF/出生全部持平；代价每份约 +0.8s
  （≈2.1s→2.9s/份，顺序批口径）、镜像 +56MB。
- v4 det 在 v6 模型上的旧参数表现优于 v6 官方参数：官方阈值偏松产生干扰框，
  CIN 姓名掉 1 份（B1/P1 对比）。
- P3 姓名最高（81，RG 全中）但 CIN 丢一份证件号与 CPF——CPF 为关键字段，
  一票否决。P5 高分辨率无校验收益且最慢，排除。
- rec 与字典配套性不受影响：det 为分割模型无字典，rec 的
  `ValidateRecDictionary` 启动校验照常把关。
- 评测开关保留：ocr-lab `-det-onnx`（与 `-rec-onnx` 对称）、
  `OCR_LAB_DET_LIMIT/THRESH/BOX_THRESH/UNCLIP` 环境变量（`detOptions()`），
  batch 评测与逐步骤模式共用。

## 未验证项

- 单轮结果；稳定性复跑与逐份 diff 见仓库后续记录（普通批跑此前三轮无波动，
  KleidiAI 波动仅影响 CPU 采样模式，已有回归测试锁定）。
- 生产部署（容器）下的单请求延迟与内存占用未测；镜像需重建以携带 59MB 模型。
