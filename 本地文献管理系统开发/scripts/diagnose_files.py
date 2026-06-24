#!/usr/bin/env python3
"""
文件格式诊断脚本 - 检查 papers/ 目录下的文件真实格式
用法：python scripts/diagnose_files.py
"""

import os
import sys
import json

PDF_SIGNATURE = b'%PDF'
ZIP_SIGNATURE = b'PK\x03\x04'
CAJ_SIGNATURE = b'CAJ'
HTML_SIGNATURES = [b'<!DOCTYPE', b'<html', b'<HTML', b'<?xml']


def check_file(path):
    """检查文件真实格式"""
    result = {
        "path": path,
        "size_kb": 0,
        "header_hex": "",
        "header_text": "",
        "detected_format": "unknown",
        "is_valid_pdf": False
    }

    try:
        size = os.path.getsize(path)
        result["size_kb"] = round(size / 1024, 1)

        with open(path, 'rb') as f:
            header = f.read(200)

        result["header_hex"] = header[:20].hex().upper()
        result["header_text"] = header[:50].decode('utf-8', errors='replace').replace('\n', ' ').replace('\r', ' ')

        # 检测格式
        if header.startswith(PDF_SIGNATURE):
            result["detected_format"] = "PDF"
            result["is_valid_pdf"] = True
            # 检查是否有 EOF
            f.seek(-50, 2)  # 文件末尾50字节
            tail = f.read()
            if b'%%EOF' in tail:
                result["detected_format"] = "PDF (完整)"
            else:
                result["detected_format"] = "PDF (不完整，缺少 EOF)"
        elif header.startswith(ZIP_SIGNATURE):
            result["detected_format"] = "ZIP (可能为 CAJ 或加密文件)"
        elif header.startswith(CAJ_SIGNATURE):
            result["detected_format"] = "CAJ (知网私有格式)"
        elif any(header.startswith(h) for h in HTML_SIGNATURES):
            result["detected_format"] = "HTML (可能是下载页面/错误页)"
        elif header.startswith(b'Rar!'):
            result["detected_format"] = "RAR 压缩包"
        elif header.startswith(b'7z'):
            result["detected_format"] = "7Z 压缩包"
        else:
            # 尝试更多检查
            if b'Adobe' in header[:100] or b'PDF' in header[:100]:
                result["detected_format"] = "可能是 PDF 变体"
            elif b'<!' in header[:10] or b'<h' in header[:10]:
                result["detected_format"] = "HTML 页面"
            else:
                result["detected_format"] = f"未知 (前4字节: {header[:4].hex().upper()})"

    except Exception as e:
        result["detected_format"] = f"读取错误: {e}"

    return result


def main():
    papers_dir = "papers"
    if not os.path.exists(papers_dir):
        print(f"错误: 目录 {papers_dir} 不存在")
        sys.exit(1)

    files = [f for f in os.listdir(papers_dir) if f.lower().endswith('.pdf')]

    if not files:
        print(f"目录 {papers_dir} 中没有 .pdf 文件")
        sys.exit(0)

    print(f"扫描 {papers_dir}/ 目录，共 {len(files)} 个文件\n")
    print(f"{'文件名':<60} {'大小':>8} {'真实格式':<30}")
    print("=" * 100)

    valid_pdfs = 0
    invalid_files = []

    for fname in sorted(files):
        path = os.path.join(papers_dir, fname)
        info = check_file(path)

        short_name = fname if len(fname) <= 58 else fname[:55] + "..."
        print(f"{short_name:<60} {info['size_kb']:>7}KB {info['detected_format']:<30}")

        if info['is_valid_pdf'] and info['detected_format'] == 'PDF (完整)':
            valid_pdfs += 1
        else:
            invalid_files.append((fname, info['detected_format']))

    print("=" * 100)
    print(f"\n总结: {valid_pdfs}/{len(files)} 个是真正的 PDF 文件")

    if invalid_files:
        print(f"\n⚠️ 以下 {len(invalid_files)} 个文件不是标准 PDF，需要处理:")
        for fname, fmt in invalid_files:
            print(f"  • {fname}: {fmt}")
        print("\n解决方案:")
        print("  1. 用 Adobe Acrobat 或福昕阅读器打开文件，选择'打印'→'打印为PDF'重新保存")
        print("  2. 如果是 CAJ 格式，用 CAJViewer 打开后导出为 PDF")
        print("  3. 如果是 HTML 页面，说明下载失败，需要重新从知网下载")
        print("  4. 如果文件损坏，尝试重新下载")


if __name__ == "__main__":
    main()
