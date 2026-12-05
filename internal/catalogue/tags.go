package catalogue

import (
	"context"
	"slices"

	"github.com/ppxb/miyabi/internal/domain"
)

func (s *Service) Tags(ctx context.Context, zone domain.Zone) ([]domain.TagCategory, error) {
	reader, ok := s.javdb.(interface {
		Tags(context.Context, domain.Zone) ([]domain.TagCategory, error)
	})
	if !ok {
		return nil, domain.E(domain.KindUpstream, "JavDB 分类暂不可用", nil)
	}
	return s.tags.getDefault(ctx, string(zone), func(ctx context.Context) ([]domain.TagCategory, error) {
		return reader.Tags(ctx, zone)
	})
}

// namedMovieTags drops retired taxonomy ids that cannot be displayed without
// a name. JavDB detail data supplies tag names directly now.
func namedMovieTags(tags []domain.Tag) []domain.Tag {
	return slices.DeleteFunc(tags, func(tag domain.Tag) bool { return tag.Name == "" })
}
