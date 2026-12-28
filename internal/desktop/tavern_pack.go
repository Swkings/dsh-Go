package desktop

import (
	"context"

	"github.com/Swkings/dsh-Go/internal/tavern"
)

func (s *Service) TavernPacks(includeRemoved bool) ([]tavern.PackVersion, error) {
	return s.tavern.Packs(includeRemoved)
}

func (s *Service) TavernImportPack(ctx context.Context) (*tavern.PackImport, error) {
	name, raw, err := s.imports.read(ctx, "pack", s.native().TavernPack, "*.dshpack")
	if err != nil || name == "" {
		return nil, err
	}
	result, err := s.tavern.ImportPack(ctx, raw)
	if err != nil {
		return nil, err
	}
	return &result, nil
}

func (s *Service) TavernExportPack(ref tavern.PackRef) (bool, error) {
	raw, err := s.tavern.ExportPack(ref)
	if err != nil {
		return false, err
	}
	return s.saveTavernFile(raw, "gameplay", "dshpack")
}

func (s *Service) TavernExportPackResource(ref tavern.PackRef, localID string) (bool, error) {
	data, ext, err := s.tavern.PackResource(ref, localID)
	if err != nil {
		return false, err
	}
	return s.saveTavernFile(data, "resource", ext)
}

func (s *Service) TavernRemovePack(ref tavern.PackRef, expected tavern.PackRevision, operationID string) (tavern.PackRemoval, error) {
	return s.tavern.RemovePack(ref, expected, operationID)
}

func (s *Service) TavernImportPackCast(ref tavern.PackRef, localCastID, domainID, operationID string) (tavern.PackCast, error) {
	return s.tavern.ImportPackCast(ref, localCastID, domainID, operationID)
}

func (s *Service) TavernReadPackCast(domainID, operationID string) (*tavern.PackCast, error) {
	return s.tavern.ReadPackCast(domainID, operationID)
}

func (s *Service) TavernImportPackMember(ref tavern.PackRef, localCastID, domainID, operationID string) (tavern.PackCast, error) {
	return s.tavern.ImportPackMember(ref, localCastID, domainID, operationID)
}

func (s *Service) TavernPackCardSources(cardID, chatID string) (tavern.PackCardOptions, error) {
	return s.tavern.PackCardSources(cardID, chatID)
}

func (s *Service) TavernPreviewPackCard(req tavern.PackCardRequest) (tavern.PackCardPreview, error) {
	return s.tavern.PreviewPackCard(req)
}

func (s *Service) TavernExportPackCard(req tavern.PackCardRequest, expectedPreviewID string) (bool, error) {
	data, err := s.tavern.ExportPackCard(req, expectedPreviewID)
	if err != nil {
		return false, err
	}
	return s.saveTavernFile(data, "character", "json")
}

func (s *Service) TavernPackDraftSources(cardID string) ([]tavern.BookInfo, error) {
	return s.tavern.PackDraftSources(cardID)
}

func (s *Service) TavernPackAuthorDrafts(cardID string) ([]tavern.PackAuthorDraft, error) {
	return s.tavern.PackAuthorDrafts(cardID)
}

func (s *Service) TavernPackDraftMedia(cardID, draftID string, revision int) ([]tavern.PackDraftAsset, error) {
	return s.tavern.PackDraftMedia(cardID, draftID, revision)
}

func (s *Service) TavernPreviewPackDraft(req tavern.PackDraftRequest) (tavern.PackDraftPreview, error) {
	return s.tavern.PreviewPackDraft(req)
}

func (s *Service) TavernExportPackDraft(req tavern.PackDraftRequest, expectedPreviewID string) (bool, error) {
	raw, err := s.tavern.ExportPackDraft(req, expectedPreviewID)
	if err != nil {
		return false, err
	}
	return s.saveTavernFile(raw, "gameplay", "dshpack")
}
