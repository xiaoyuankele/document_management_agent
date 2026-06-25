package application

import (
	"context"
	"fmt"
	"log"
	"sort"
	"time"

	"paper-quest/internal/application/agents"
	"paper-quest/internal/domain"
)

// GraphStore 图数据存储接口
type GraphStore interface {
	// Citation
	SaveCitations(ctx context.Context, citations []*domain.Citation) error
	FindCitationsBySource(ctx context.Context, docID string) ([]*domain.Citation, error)
	FindCitationsByTarget(ctx context.Context, docID string) ([]*domain.Citation, error)

	// Entity
	SaveEntities(ctx context.Context, entities []*domain.Entity) error
	FindEntitiesByDocument(ctx context.Context, docID string) ([]*domain.Entity, error)
	FindDocumentsByEntity(ctx context.Context, entityID string) ([]string, error)

	// Document-Entity
	SaveDocumentEntities(ctx context.Context, des []*domain.DocumentEntity) error

	// Graph data for visualization
	GetGraphData(ctx context.Context, centerDocID string, depth int, maxNodes int) (*domain.GraphData, error)
	GetGraphDataByEntity(ctx context.Context, entityName string, maxNodes int) (*domain.GraphData, error)

	// Schema
	InitGraphSchema(ctx context.Context) error
}

// GraphService 知识图谱服务
type GraphService struct {
	store             GraphStore
	docRepo           domain.DocumentRepository
	citationExtractor *agents.CitationExtractor
	entityExtractor   *agents.EntityExtractor
}

func NewGraphService(
	store GraphStore,
	docRepo domain.DocumentRepository,
	citationExtractor *agents.CitationExtractor,
	entityExtractor *agents.EntityExtractor,
) *GraphService {
	return &GraphService{
		store:             store,
		docRepo:           docRepo,
		citationExtractor: citationExtractor,
		entityExtractor:   entityExtractor,
	}
}

// BuildGraphForDocument 为单篇文献构建知识图谱（引用+实体）
func (s *GraphService) BuildGraphForDocument(ctx context.Context, docID, fullText string, doc *domain.Document) error {
	start := time.Now()
	log.Printf("[GraphService] building graph for %s...", doc.Title)

	// 1. 提取引用
	citations, err := s.citationExtractor.ExtractCitations(ctx, docID, fullText)
	if err != nil {
		log.Printf("[GraphService] citation extraction failed: %v", err)
	} else if len(citations) > 0 {
		// 转换为指针切片
		citePtrs := make([]*domain.Citation, len(citations))
		for i := range citations {
			citePtrs[i] = &citations[i]
		}
		if err := s.store.SaveCitations(ctx, citePtrs); err != nil {
			log.Printf("[GraphService] save citations failed: %v", err)
		} else {
			log.Printf("[GraphService] saved %d citations", len(citations))
		}
	}

	// 2. 提取实体
	des, err := s.entityExtractor.ExtractEntities(ctx, docID, doc.Title, doc.Abstract, doc.Techniques, doc.Domains)
	if err != nil {
		log.Printf("[GraphService] entity extraction failed: %v", err)
	} else if len(des) > 0 {
		// 转换为指针切片
		dePtrs := make([]*domain.DocumentEntity, len(des))
		for i := range des {
			dePtrs[i] = &des[i]
		}
		// 构造 Entity 对象
		entities := make([]*domain.Entity, 0, len(des))
		for _, de := range dePtrs {
			entities = append(entities, &domain.Entity{
				ID:   de.EntityID,
				Name: de.EntityID, // 暂时用 ID 作为名称，后续可以维护实体表
				Type: de.Context,
			})
		}
		if err := s.store.SaveEntities(ctx, entities); err != nil {
			log.Printf("[GraphService] save entities failed: %v", err)
		}
		if err := s.store.SaveDocumentEntities(ctx, dePtrs); err != nil {
			log.Printf("[GraphService] save document-entities failed: %v", err)
		} else {
			log.Printf("[GraphService] saved %d entities", len(des))
		}
	}

	log.Printf("[GraphService] graph built for %s in %.1fs", doc.Title, time.Since(start).Seconds())
	return nil
}

// FindRelatedDocuments 查找相关文献（多维度）
func (s *GraphService) FindRelatedDocuments(ctx context.Context, docID string, topK int) ([]*domain.RelatedDocument, error) {
	start := time.Now()
	log.Printf("[GraphService] finding related docs for %s...", docID)

	doc, err := s.docRepo.FindByID(ctx, docID)
	if err != nil || doc == nil {
		return nil, fmt.Errorf("document not found: %s", docID)
	}

	scoreMap := make(map[string]*domain.RelatedDocument)

	// 1. 直接引用关系
	outCites, _ := s.store.FindCitationsBySource(ctx, docID)
	for _, c := range outCites {
		if c.CitedDocID != "" {
			scoreMap[c.CitedDocID] = &domain.RelatedDocument{
				Document:     nil, // 延迟加载
				RelationType: "citation",
				Score:        0.9,
				Reason:       fmt.Sprintf("引用了《%s》", c.CitedTitle),
			}
		}
	}

	inCites, _ := s.store.FindCitationsByTarget(ctx, docID)
	for _, c := range inCites {
		if c.SourceDocID != "" {
			scoreMap[c.SourceDocID] = &domain.RelatedDocument{
				Document:     nil,
				RelationType: "cited_by",
				Score:        0.85,
				Reason:       "被本文引用",
			}
		}
	}

	// 2. 共享实体关系
	entities, _ := s.store.FindEntitiesByDocument(ctx, docID)
	for _, ent := range entities {
		docIDs, _ := s.store.FindDocumentsByEntity(ctx, ent.ID)
		for _, relatedID := range docIDs {
			if relatedID == docID {
				continue
			}
			if existing, ok := scoreMap[relatedID]; ok {
				existing.Score += 0.3
				existing.Reason += fmt.Sprintf("、共享实体: %s", ent.Name)
				if existing.RelationType != "co_occurrence" {
					existing.RelationType = "co_occurrence"
				}
			} else {
				scoreMap[relatedID] = &domain.RelatedDocument{
					Document:     nil,
					RelationType: "shared_entity",
					Score:        0.5,
					Reason:       fmt.Sprintf("共享实体: %s", ent.Name),
				}
			}
		}
	}

	// 3. 加载文献详情
	var results []*domain.RelatedDocument
	for id, rd := range scoreMap {
		relatedDoc, err := s.docRepo.FindByID(ctx, id)
		if err != nil || relatedDoc == nil {
			continue
		}
		rd.Document = relatedDoc
		results = append(results, rd)
	}

	// 排序
	sort.Slice(results, func(i, j int) bool {
		return results[i].Score > results[j].Score
	})

	if len(results) > topK {
		results = results[:topK]
	}

	log.Printf("[GraphService] found %d related docs in %.1fs", len(results), time.Since(start).Seconds())
	return results, nil
}

// GetVisualizationData 获取可视化图数据
func (s *GraphService) GetVisualizationData(ctx context.Context, docID string, maxDepth int) (*domain.GraphData, error) {
	return s.store.GetGraphData(ctx, docID, maxDepth, 100)
}

// GetEntityGraph 获取实体为中心的图
func (s *GraphService) GetEntityGraph(ctx context.Context, entityName string) (*domain.GraphData, error) {
	return s.store.GetGraphDataByEntity(ctx, entityName, 100)
}
