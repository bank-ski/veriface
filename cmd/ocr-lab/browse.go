package main

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// ocr-lab 是本地回环实验台（无鉴权），目录浏览只暴露给本机样本/导出目录，
// 不应对公网开放——与 face-server 等 Redis/llama-server 同口径。
//
// treeNode 文件树节点：目录递归展开，文件只收图片（流水线可解码的格式）。
type treeNode struct {
	Name     string      `json:"name"`
	Path     string      `json:"path"`
	Dir      bool        `json:"dir"`
	Children []*treeNode `json:"children,omitempty"`
}

var browseImageExts = map[string]bool{".jpg": true, ".jpeg": true, ".png": true, ".webp": true}

const (
	browseNodeLimit = 20000 // 目录 + 文件总节点上限（防误填根目录拖垮内存/前端）
	browseMaxDepth  = 8
)

// browseDir 校验并递归构建目录树：隐藏项（. 开头）跳过；目录在前、
// 纯数字名按数值排序（样本目录是 CIN/1、CIN/2…）。
func browseDir(root string) (*treeNode, error) {
	fi, err := os.Stat(root)
	if err != nil {
		return nil, fmt.Errorf("访问目录: %w", err)
	}
	if !fi.IsDir() {
		return nil, fmt.Errorf("%s 不是目录", root)
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, fmt.Errorf("规范化路径: %w", err)
	}
	node := &treeNode{Name: filepath.Base(abs), Path: abs, Dir: true}
	count := 1
	if err := fillTreeNode(node, &count, 0); err != nil {
		return nil, err
	}
	return node, nil
}

func fillTreeNode(node *treeNode, count *int, depth int) error {
	if depth >= browseMaxDepth {
		return nil
	}
	entries, err := os.ReadDir(node.Path)
	if err != nil {
		return nil // 单个目录不可读（权限等）不致命，展示为空目录
	}
	var dirs, files []*treeNode
	for _, e := range entries {
		name := e.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		if *count >= browseNodeLimit {
			return fmt.Errorf("目录节点超过上限 %d（%s）：请指向更小的样本目录", browseNodeLimit, node.Path)
		}
		full := filepath.Join(node.Path, name)
		if e.IsDir() {
			child := &treeNode{Name: name, Path: full, Dir: true}
			*count++
			if err := fillTreeNode(child, count, depth+1); err != nil {
				return err
			}
			dirs = append(dirs, child)
			continue
		}
		if browseImageExts[strings.ToLower(filepath.Ext(name))] {
			files = append(files, &treeNode{Name: name, Path: full})
			*count++
		}
	}
	sort.SliceStable(dirs, func(i, j int) bool { return nameLess(dirs[i].Name, dirs[j].Name) })
	sort.SliceStable(files, func(i, j int) bool { return nameLess(files[i].Name, files[j].Name) })
	node.Children = append(dirs, files...)
	return nil
}

// nameLess 目录/文件名排序：纯数字按数值，其余字典序。
func nameLess(a, b string) bool {
	na, ea := strconv.Atoi(a)
	nb, eb := strconv.Atoi(b)
	if ea == nil && eb == nil && na != nb {
		return na < nb
	}
	return a < b
}

type browseRequest struct {
	Path string `json:"path"`
}

func handleBrowse(w http.ResponseWriter, r *http.Request) {
	var req browseRequest
	if err := decodeJSONBody(r, &req); err != nil {
		httpError(w, http.StatusBadRequest, "%v", err)
		return
	}
	if strings.TrimSpace(req.Path) == "" {
		httpError(w, http.StatusBadRequest, "缺少 path（样本根目录）")
		return
	}
	root, err := browseDir(req.Path)
	if err != nil {
		httpError(w, http.StatusBadRequest, "%v", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"root": root})
}

type openRequest struct {
	Front string `json:"front"`
	Type  string `json:"type"`
}

// pairBack 点击正面图时自动配对同目录的反面（样本目录约定 正面.*/反面.*，
// 与批量评测 findSide 同规则）；点击反面本身则单面执行。
func pairBack(frontPath string) string {
	if strings.HasPrefix(filepath.Base(frontPath), "反面") {
		return ""
	}
	return findSide(filepath.Dir(frontPath), "反面")
}

// startSessionFromSides 建会话并执行第一步（质量门），upload/open 共用。
func startSessionFromSides(front, back *sideState, kindHint, frontPath, backPath string) (*uploadResponse, error) {
	if front == nil {
		return nil, fmt.Errorf("正面缺失")
	}
	s, err := newSession(front, back, kindHint, recipe)
	if err != nil {
		return nil, fmt.Errorf("创建会话: %w", err)
	}
	res, err := s.runNext(models)
	if err != nil {
		return nil, fmt.Errorf("质量门: %w", err)
	}
	sessions.mu.Lock()
	sessions.m[s.id] = s
	sessions.mu.Unlock()

	originals := map[string]string{"front": jpegDataURL(front.orig)}
	if back != nil {
		originals["back"] = jpegDataURL(back.orig)
	}
	return &uploadResponse{
		ID: s.id, Steps: stepDefs, Result: res, Originals: originals,
		FrontPath: frontPath, BackPath: backPath,
	}, nil
}

func handleOpen(w http.ResponseWriter, r *http.Request) {
	var req openRequest
	if err := decodeJSONBody(r, &req); err != nil {
		httpError(w, http.StatusBadRequest, "%v", err)
		return
	}
	if strings.TrimSpace(req.Front) == "" {
		httpError(w, http.StatusBadRequest, "缺少 front（图片绝对路径）")
		return
	}
	frontPath, err := filepath.Abs(req.Front)
	if err != nil {
		httpError(w, http.StatusBadRequest, "规范化路径: %v", err)
		return
	}
	front, err := loadSide(frontPath, "front")
	if err != nil {
		httpError(w, http.StatusBadRequest, "读取 %s: %v", filepath.Base(frontPath), err)
		return
	}
	backPath := pairBack(frontPath)
	back, _ := loadSide(backPath, "back") // 反面缺失/解码失败按单面继续
	resp, err := startSessionFromSides(front, back, req.Type, frontPath, backPath)
	if err != nil {
		httpError(w, http.StatusInternalServerError, "%v", err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}
