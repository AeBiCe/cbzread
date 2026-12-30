# The model

`find.onnx` and `boxes.onnx` are parts of `detector-v4-s_int8.onnx` from
<https://huggingface.co/ogkalu/comic-text-and-bubble-detector>, by ogkalu, under
the Apache License 2.0 (<https://www.apache.org/licenses/LICENSE-2.0>). The
weights are unchanged. The last part of the model is left out, because the Go
library that runs it lacks some of the operations there; `detect.go` does what is
needed between the two parts.

    sha256 of the original:
    5fe9e4f576e49d4e7e8b0e029d6d3cdc252abd4694113e1cae120e62c931ea79

To make them again:

    go run cut.go detector-v4-s_int8.onnx find.onnx images linear_7,layer_norm_2
    go run cut.go detector-v4-s_int8.onnx boxes.onnx gather_1,gather sigmoid
