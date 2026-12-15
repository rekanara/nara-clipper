#!/usr/bin/env python3
# SPDX-License-Identifier: AGPL-3.0-only
# Copyright (c) 2026 Rekanara Digital Labs
"""Export the LR-ASD active speaker model (MIT, Junhua Liao) to ONNX for the engine (decision D51).

Run once when the model changes, then attach the .onnx to a GitHub release and pin its URL and sha256 in
engine/src/naraclipper/core/models.py. Torch is needed here only, never at engine runtime:

    git clone https://github.com/Junhua-Liao/LR-ASD /tmp/LR-ASD && git -C /tmp/LR-ASD checkout 1b6dcd2d
    uv run --with torch --with onnx --with onnxruntime scripts/export-asd.py /tmp/LR-ASD lr-asd-ava.onnx

The engine feeds 13 MFCC at 100 Hz (audio, shape 1 x 4T x 13) and grayscale 112x112 face crops at 25 fps
(video, 1 x T x 112 x 112, values 0..255) and reads one logit per video frame (score, > 0 = speaking).
"""

import sys

import numpy as np
import onnxruntime as ort
import torch

repo, out = sys.argv[1], sys.argv[2]
sys.path.insert(0, repo)
from loss import lossAV  # noqa: E402
from model.Model import ASD_Model  # noqa: E402


class Net(torch.nn.Module):
    def __init__(self) -> None:
        super().__init__()
        self.model, self.lossAV = ASD_Model(), lossAV()
        # MaxPool3d on the 4D audio tensor exports, but onnxruntime rejects it; MaxPool2d is the same math.
        for enc in (self.model.audioEncoder,):
            enc.pool1 = torch.nn.MaxPool2d((1, 3), (1, 2), (0, 1))
            enc.pool2 = torch.nn.MaxPool2d((1, 3), (1, 2), (0, 1))

    def forward(self, audio: torch.Tensor, video: torch.Tensor) -> torch.Tensor:
        a = self.model.forward_audio_frontend(audio)
        v = self.model.forward_visual_frontend(video)
        return self.lossAV.FC(self.model.forward_audio_visual_backend(a, v))[:, 1]


net = Net().eval()
state = torch.load(f"{repo}/weight/pretrain_AVA.model", map_location="cpu")
own = net.state_dict()
missing = [k for k in own if k not in state]
assert not missing, f"weights missing for {missing[:5]}"
net.load_state_dict({k: v for k, v in state.items() if k in own})

t = 100
a, v = torch.randn(1, 4 * t, 13), torch.randint(0, 255, (1, t, 112, 112)).float()
torch.onnx.export(
    net, (a, v), out, input_names=["audio", "video"], output_names=["score"],
    dynamic_axes={"audio": {1: "ta"}, "video": {1: "t"}, "score": {0: "t"}}, opset_version=17, dynamo=False,
)  # fmt: skip
sess = ort.InferenceSession(out, providers=["CPUExecutionProvider"])
for secs in (1, 6):
    t = 25 * secs
    a, v = torch.randn(1, 4 * t, 13), torch.randint(0, 255, (1, t, 112, 112)).float()
    with torch.no_grad():
        ref = net(a, v).numpy()
    got = sess.run(None, {"audio": a.numpy(), "video": v.numpy()})[0]
    diff = float(np.abs(got - ref).max())
    assert got.shape == (t,) and diff < 1e-4, (got.shape, diff)
    print(f"{secs}s: {t} scores, max diff vs torch {diff:.1e}")
print("wrote", out)
