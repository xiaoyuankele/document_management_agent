package parser

// go_pdf.go - 已弃用，所有 PDF 解析逻辑迁移到 MinerU HTTP 服务
// 保留此文件仅为向后兼容：NewGoPDFParser 工厂函数委托给 MinerUClient

// NewGoPDFParser 返回 PDFParser 接口（使用新的 MinerU 解析服务）
// 解析服务地址: http://localhost:11500
// 启动方式: cd scripts && python pdf_parser_server.py --server
func NewGoPDFParser() PDFParser {
	return NewMinerUClient("")
}
