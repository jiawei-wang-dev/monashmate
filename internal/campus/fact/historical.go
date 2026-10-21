package fact

import "context"

// HistoricalReader is an explicit replay-only read boundary. Online
// ValidateChunks remains active-only and does not call this interface.
type HistoricalReader interface {
	ValidateHistoricalChunks(context.Context, []string, ValidationScope) (map[string]ValidatedChunk, error)
}

func (s *MySQLStore) ValidateHistoricalChunks(
	ctx context.Context,
	chunkIDs []string,
	scope ValidationScope,
) (map[string]ValidatedChunk, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	if len(chunkIDs) == 0 {
		return map[string]ValidatedChunk{}, nil
	}
	statement, arguments := buildHistoricalValidateChunksQuery(chunkIDs, scope)
	rows, err := s.db.QueryContext(ctx, statement, arguments...)
	if err != nil {
		return nil, unavailable("validate historical chunks", err)
	}
	defer rows.Close()
	validated := make(map[string]ValidatedChunk, len(chunkIDs))
	for rows.Next() {
		value, scanErr := scanValidatedChunk(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		validated[value.Chunk.ID] = value
	}
	if err := rows.Err(); err != nil {
		return nil, unavailable("iterate historical chunks", err)
	}
	return validated, nil
}

var _ HistoricalReader = (*MySQLStore)(nil)
