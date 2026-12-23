package scrape

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/ppxb/miyabi/internal/database"
	"github.com/ppxb/miyabi/internal/domain"
	"github.com/ppxb/miyabi/internal/drive"
	"github.com/ppxb/miyabi/internal/ent"
	"github.com/ppxb/miyabi/internal/ent/file"
	"github.com/ppxb/miyabi/internal/ent/movie"
	"github.com/ppxb/miyabi/internal/ent/subtitle"
	"github.com/ppxb/miyabi/internal/export"
	"github.com/ppxb/miyabi/internal/pan"
	"github.com/ppxb/miyabi/internal/tasks"
)

func (service *Service) publishMovie(ctx context.Context, sess drive.Session, job tasks.Job, input Payload) error {
	// The unfinished task retains these cache files during remote queries
	// and local export, until the final transaction publishes movie references.
	artwork := *input.Artwork
	poster, err := service.images.ReadURL(artwork.Poster)
	if err != nil {
		return fmt.Errorf("read cached poster: %w", err)
	}
	fanart, err := service.images.ReadURL(artwork.Fanart)
	if err != nil {
		return fmt.Errorf("read cached fanart: %w", err)
	}
	// Reuse the short-lived directory cache to avoid re-listing shared folders,
	// while verifying each target video's live remote position before export.
	directories, err := service.Directories(ctx, sess, input.MetadataPayload)
	if err != nil {
		return err
	}
	snapshot := &domain.MetadataSnapshot{
		Code:          input.Code,
		AccountID:     input.Source.AccountID,
		DirectoryID:   input.Source.Directory.ID,
		PosterVersion: input.PosterVersion,
	}
	var videos []pan.File
	for i, directory := range directories {
		for _, entry := range directory.Files {
			if directory.VideoIDs[entry.ID] {
				videos = append(videos, entry)
			}
		}
		if err := service.db.Task.UpdateOneID(job.ID).SetProgress((i + 1) * 100 / len(directories)).Exec(ctx); err != nil {
			return err
		}
	}
	// Deduplicate and sort all videos across all directories
	seenVideos := make(map[string]bool, len(videos))
	uniqueVideos := make([]pan.File, 0, len(videos))
	for _, v := range videos {
		if !seenVideos[v.ID] {
			seenVideos[v.ID] = true
			uniqueVideos = append(uniqueVideos, v)
		}
	}
	videos = uniqueVideos
	snapshot.Videos = VideoFingerprint(videos)
	poster, err = service.decorateArtwork(ctx, job.ID, &input, videos, poster)
	if err != nil {
		return err
	}

	if err := service.exportMgr.WithConfig(func(cfg export.Config) error {
		return sess.WithSource(ctx, func() error {
			record, err := service.db.Movie.Query().Where(movie.IDEQ(input.MovieID)).
				Select(movie.FieldID, movie.FieldManualCode, movie.FieldMetadataSnapshot).Only(ctx)
			if err != nil {
				return err
			}
			if record.ManualCode != input.ManualCode {
				return domain.E(domain.KindConflict, "影片番号已纠正，请使用新的刮削任务", nil)
			}
			if input.SelectedJavDBID != "" {
				linked, err := service.db.Movie.Query().Where(movie.JavdbIDEQ(input.SelectedJavDBID), movie.IDNEQ(input.MovieID)).Exist(ctx)
				if err != nil {
					return err
				}
				if linked {
					return domain.E(domain.KindConflict, "该 JavDB 条目已关联到媒体库中的另一部影片", nil)
				}
			}
			// A scan may have reconciled the index while artwork was downloading.
			// Check again under the source/export locks before creating any sidecars.
			files, err := service.db.File.Query().Where(database.LibraryFiles(input.Source), file.MovieIDEQ(input.MovieID)).All(ctx)
			if err != nil {
				return err
			}
			current := make([]pan.File, 0, len(files))
			for _, entry := range files {
				current = append(current, pan.File{ID: entry.FileID, ParentID: entry.ParentID, Name: entry.Name, Size: entry.Size, SHA1: entry.Sha1})
			}
			if len(current) == 0 {
				return domain.E(domain.KindConflict, "媒体文件索引已变化，请重新扫描", nil)
			}
			if VideoFingerprint(current) != snapshot.Videos {
				// A shared task may overlap a rescan that adds or moves a part.
				// Retry publication from saved artwork using fresh directory listings.
				service.dirMu.Lock()
				clear(service.dirCache)
				service.dirMu.Unlock()
				return &domain.RetryError{Cause: domain.E(domain.KindConflict, "媒体文件索引已更新，等待重新导出", nil)}
			}
			for i := range videos {
				videos[i].ID = domain.FileReference(input.Source.AccountID, videos[i].ID)
			}
			return service.publishExport(ctx, cfg, job.ID, input, record, snapshot, videos, poster, fanart)
		})
	}); err != nil {
		return fmt.Errorf("publish movie: %w", err)
	}

	if service.notifier != nil {
		service.notifier.NotifyLibraryChanged()
		service.notifier.WakePool()
	}
	return nil
}

// publishLocal completes a movie found in a local source. Its files are read
// from disk, so there are no remote positions to verify. The Emby export points
// at this server, which streams local file IDs from disk (see /api/strm/play).
func (service *Service) publishLocal(ctx context.Context, job tasks.Job, input Payload) error {
	artwork := *input.Artwork
	poster, err := service.images.ReadURL(artwork.Poster)
	if err != nil {
		return fmt.Errorf("read cached poster: %w", err)
	}
	fanart, err := service.images.ReadURL(artwork.Fanart)
	if err != nil {
		return fmt.Errorf("read cached fanart: %w", err)
	}
	if err := service.exportMgr.WithConfig(func(cfg export.Config) error {
		record, err := service.db.Movie.Query().Where(movie.IDEQ(input.MovieID)).
			Select(movie.FieldID, movie.FieldManualCode, movie.FieldMetadataSnapshot).Only(ctx)
		if err != nil {
			return err
		}
		if record.ManualCode != input.ManualCode {
			return domain.E(domain.KindConflict, "影片番号已纠正，请使用新的刮削任务", nil)
		}
		files, err := service.db.File.Query().Where(database.LibraryFiles(input.Source), file.MovieIDEQ(input.MovieID)).All(ctx)
		if err != nil {
			return err
		}
		if len(files) == 0 {
			return domain.E(domain.KindConflict, "媒体文件索引已变化，请重新扫描", nil)
		}
		// The 115 export owns the Emby directory of a movie that also has 115
		// files; writing local .strm files there would remove its .strm files.
		shared, err := service.db.File.Query().
			Where(file.MovieIDEQ(input.MovieID), file.AccountIDNEQ(domain.LocalAccountID)).Exist(ctx)
		if err != nil {
			return err
		}
		exported := !shared && cfg.Validate() == nil
		videos := make([]pan.File, 0, len(files))
		for _, entry := range files {
			// Files inside the export directory are already Emby's; exporting
			// them would overwrite a .strm with a link to itself.
			if exported && withinDir(cfg.EmbyDir, entry.Path) {
				exported = false
			}
			videos = append(videos, pan.File{ID: entry.FileID, Name: entry.Name, Size: entry.Size})
		}
		// Without an export, keep the snapshot describing the existing one so its
		// owner can still find and replace it.
		if !exported {
			return ent.WithTx(ctx, service.db, func(tx *ent.Tx) error {
				if err := markMaleActors(ctx, tx, input.MaleActors); err != nil {
					return err
				}
				if err := SaveMovieMetadata(ctx, tx, input.MovieID, input.Document); err != nil {
					return err
				}
				return service.commitPublished(ctx, tx, cfg, job.ID, input, nil, "", nil, nil)
			})
		}
		snapshot := &domain.MetadataSnapshot{
			Code:          input.Code,
			AccountID:     input.Source.AccountID,
			DirectoryID:   input.Source.Directory.ID,
			PosterVersion: input.PosterVersion,
			Videos:        VideoFingerprint(videos),
		}
		return service.publishExport(ctx, cfg, job.ID, input, record, snapshot, videos, poster, fanart)
	}); err != nil {
		return fmt.Errorf("publish local movie: %w", err)
	}

	if service.notifier != nil {
		service.notifier.NotifyLibraryChanged()
	}
	return nil
}

// withinDir reports whether path lies in dir. Local file paths come from
// symlink-resolved scan roots, so dir is resolved the same way.
func withinDir(dir, path string) bool {
	if resolved, err := filepath.EvalSymlinks(dir); err == nil {
		dir = resolved
	}
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// publishExport shares one publication receipt across local and cloud exports.
func (service *Service) publishExport(ctx context.Context, cfg export.Config, jobID int, input Payload,
	record *ent.Movie, snapshot *domain.MetadataSnapshot, videos []pan.File, poster, fanart []byte) error {
	oldDir, oldCode, err := service.previousExport(ctx, cfg.EmbyDir, record, input.Code)
	if err != nil {
		return err
	}
	var publication *export.Publication
	commitErr := ent.WithTx(ctx, service.db, func(tx *ent.Tx) error {
		// Resolve the canonical NFO against the actor IDs this transaction commits.
		if err := markMaleActors(ctx, tx, input.MaleActors); err != nil {
			return err
		}
		if err := SaveMovieMetadata(ctx, tx, input.MovieID, input.Document); err != nil {
			return err
		}
		doc, err := canonicalExportDocument(ctx, tx.Client(), input.MovieID, input.Document)
		if err != nil {
			return err
		}
		if directory := service.exportMgr.PublicationDirectory(); directory != "" {
			tracks, err := tx.Subtitle.Query().Where(subtitle.MovieIDEQ(input.MovieID)).All(ctx)
			if err != nil {
				return err
			}
			var managedSubtitles []string
			for _, track := range tracks {
				if relative, err := filepath.Rel(cfg.EmbyDir, track.StoragePath); err == nil && filepath.IsLocal(relative) {
					managedSubtitles = append(managedSubtitles, track.StoragePath)
				}
			}
			publication, err = export.PreparePublication(directory, cfg, jobID, input.MovieID,
				input.Code, oldCode, doc, videos, poster, fanart, managedSubtitles...)
			if err != nil {
				return err
			}
			input.PublicationID, input.PublicationDigest = publication.ID, publication.Digest
			if err := publication.Install(); err != nil {
				return err
			}
		} else {
			if _, err := export.WriteMedia(cfg, input.Code, doc, videos, poster, fanart); err != nil {
				return err
			}
			if oldDir != "" {
				if _, err := removeExportFiles(ctx, tx.Client(), input.MovieID, oldDir, oldCode); err != nil {
					return err
				}
			}
		}
		return service.commitPublished(ctx, tx, cfg, jobID, input, snapshot, oldDir, videos, publication)
	})
	return service.finishPublication(ctx, publication, commitErr)
}

// commitPublished persists the metadata, task receipt and follow-ups together.
func (service *Service) commitPublished(ctx context.Context, tx *ent.Tx, cfg export.Config, jobID int, input Payload,
	snapshot *domain.MetadataSnapshot, oldDir string, videos []pan.File, publication *export.Publication) error {
	input.Completed = true
	encoded, err := tasks.EncodePayload(input)
	if err != nil {
		return err
	}
	artwork := *input.Artwork
	update := tx.Movie.UpdateOneID(input.MovieID).SetCode(input.Code).SetMetadata(&input.Document).
		SetCover(artwork.Thumbnail).SetPoster(artwork.Poster).SetFanarts([]string{artwork.Fanart}).
		SetScrapeStatus(movie.ScrapeStatusDone)
	if snapshot != nil {
		update.SetMetadataSnapshot(snapshot)
	}
	if id := input.Document.JavDBID(); id != "" {
		update.SetJavdbID(id)
	}
	if err := update.Exec(ctx); err != nil {
		return err
	}
	if err := tx.Task.UpdateOneID(jobID).SetPayload(encoded).Exec(ctx); err != nil {
		return err
	}
	if publication != nil {
		for previous, next := range publication.SubtitleMoves {
			if err := tx.Subtitle.Update().Where(subtitle.MovieIDEQ(input.MovieID), subtitle.StoragePathEQ(previous)).
				SetStoragePath(next).SetName(filepath.Base(next)).Exec(ctx); err != nil {
				return err
			}
		}
		if len(publication.SubtitleDeletes) > 0 {
			if _, err := tx.Subtitle.Delete().Where(subtitle.MovieIDEQ(input.MovieID), subtitle.StoragePathIn(publication.SubtitleDeletes...)).Exec(ctx); err != nil {
				return err
			}
		}
	}
	if len(videos) == 0 {
		return nil
	}
	if err := service.queueSubtitlesTx(ctx, tx, input.MetadataPayload, videos, cfg); err != nil {
		return err
	}
	if service.mediaNotifier == nil || cfg.EmbyDir == "" {
		return nil
	}
	if oldDir != "" {
		if err := service.mediaNotifier.NotifyUpdatedTx(ctx, tx, oldDir); err != nil {
			return err
		}
	}
	return service.mediaNotifier.NotifyUpdatedTx(ctx, tx, export.EmbyMovieDir(cfg.EmbyDir, input.Code))
}
