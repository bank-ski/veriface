package main

import (
	"fmt"
	"os"
	"testing"

	"veriface/internal/core/face"
	"veriface/internal/core/ocr/engine"
)

func TestV6IO(t *testing.T) {
	if os.Getenv("ORT_LIB_PATH") == "" {
		t.Skip()
	}
	for _, name := range []string{"ppocrv6_medium_rec.onnx", "ppocrv6_tiny_rec.onnx", "ppocrv5_latin_rec.onnx"} {
		s, err := face.Open("../../models/ppocr/" + name)
		if err != nil {
			fmt.Printf("%s open err=%v\n", name, err)
			continue
		}
		for _, in := range s.Inputs() {
			fmt.Printf("%s input: %s %v\n", name, in.Name, in.Shape)
		}
		out := NewOutputsProbe(s)
		fmt.Printf("%s outputs: %v\n", name, out)
		// 跑一次 48x320
		r := engine.NewRunner(s, s.Inputs()[0].Name)
		in := make([]float32, 3*48*320)
		shape, data, err := r.Run(r.Name, []int64{1, 3, 48, 320}, in)
		fmt.Printf("%s run shape=%v len=%d err=%v\n", name, shape, len(data), err)
		s.Close()
	}
}

func NewOutputsProbe(s *face.Session) []string {
	var names []string
	for _, o := range s.Outputs() {
		names = append(names, fmt.Sprintf("%s%v", o.Name, o.Shape))
	}
	return names
}
