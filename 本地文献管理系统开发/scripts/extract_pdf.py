#!/usr/bin/env python3
"""
PDF 文本提取桥接脚本（PaperQuest fallback）
用于处理 rsc.io/pdf 无法解析的中文/学术 PDF（如知网 PDF）

依赖：
    pip install pdfplumber

用法：
    python extract_pdf.py <pdf_path>
    输出：JSON 到 stdout
"""

import sys
import json
import os


def extract_with_pdfplumber(path):
    import pdfplumber

    doc = {"title": "", "authors": [], "abstract": "", "full_text": "", "chunks": []}

    with pdfplumber.open(path) as pdf:
        for i, page in enumerate(pdf.pages, start=1):
            text = page.extract_text()
            if text:
                text = text.strip()
                doc["full_text"] += text + "\n"
                doc["chunks"].append({
                    "content": text,
                    "chunk_type": "unknown",
                    "page_number": i
                })

    # 简单启发式提取标题（第一页第一行或前200字）
    lines = [ln.strip() for ln in doc["full_text"].splitlines() if ln.strip()]
    if lines:
        doc["title"] = lines[0][:200]

    return doc


def extract_with_pymupdf(path):
    """PyMuPDF fallback，pdfplumber 失败时使用"""
    import fitz  # PyMuPDF

    doc = {"title": "", "authors": [], "abstract": "", "full_text": "", "chunks": []}

    with fitz.open(path) as pdf:
        for i in range(len(pdf)):
            page = pdf[i]
            text = page.get_text()
            if text:
                text = text.strip()
                doc["full_text"] += text + "\n"
                doc["chunks"].append({
                    "content": text,
                    "chunk_type": "unknown",
                    "page_number": i + 1
                })

    lines = [ln.strip() for ln in doc["full_text"].splitlines() if ln.strip()]
    if lines:
        doc["title"] = lines[0][:200]

    return doc


def main():
    if len(sys.argv) < 2:
        print(json.dumps({"error": "missing pdf path"}, ensure_ascii=False))
        sys.exit(1)

    path = sys.argv[1]
    if not os.path.exists(path):
        print(json.dumps({"error": f"file not found: {path}"}, ensure_ascii=False))
        sys.exit(1)

    errors = []

    # 1. 尝试 pdfplumber
    try:
        result = extract_with_pdfplumber(path)
        if result["full_text"] and len(result["full_text"].strip()) > 50:
            print(json.dumps(result, ensure_ascii=False))
            return
        else:
            errors.append("pdfplumber extracted empty or too short text")
    except ImportError:
        errors.append("pdfplumber not installed")
    except Exception as e:
        errors.append(f"pdfplumber failed: {e}")

    # 2. fallback 到 PyMuPDF
    try:
        result = extract_with_pymupdf(path)
        if result["full_text"] and len(result["full_text"].strip()) > 50:
            print(json.dumps(result, ensure_ascii=False))
            return
        else:
            errors.append("pymupdf extracted empty or too short text")
    except ImportError:
        errors.append("pymupdf (fitz) not installed")
    except Exception as e:
        errors.append(f"pymupdf failed: {e}")

    # 3. 都失败了
    print(json.dumps({
        "error": "all extractors failed",
        "details": errors,
        "full_text": "",
        "chunks": []
    }, ensure_ascii=False))


if __name__ == "__main__":
    main()
