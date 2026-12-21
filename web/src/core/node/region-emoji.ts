import generatedGeoCatalog from './geo-catalog.generated.json';

/**
 * 地区 Emoji 映射表（由 Go internal/core/geo.go 生成，go run ./scripts/gen-geo-catalog.go）
 */
export const REGION_EMOJI: Record<string, string> = generatedGeoCatalog.regionEmoji;
