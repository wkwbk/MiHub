import type * as echartsCore from 'echarts/core';
import { feature } from 'topojson-client';
import countriesAtlas from 'world-atlas/countries-110m.json';

// ISO 3166-1 numeric code (zero-padded 3-digit string used in world-atlas) -> ISO 3166-1 alpha-2 code
const ISO_NUM_TO_ALPHA2: Record<string, string> = {
  '004': 'AF',
  '008': 'AL',
  '012': 'DZ',
  '024': 'AO',
  '010': 'AQ',
  '032': 'AR',
  '051': 'AM',
  '036': 'AU',
  '040': 'AT',
  '031': 'AZ',
  '044': 'BS',
  '050': 'BD',
  '112': 'BY',
  '056': 'BE',
  '084': 'BZ',
  '204': 'BJ',
  '064': 'BT',
  '068': 'BO',
  '070': 'BA',
  '072': 'BW',
  '076': 'BR',
  '096': 'BN',
  '100': 'BG',
  '854': 'BF',
  '108': 'BI',
  '116': 'KH',
  '120': 'CM',
  '124': 'CA',
  '140': 'CF',
  '148': 'TD',
  '152': 'CL',
  '156': 'CN',
  '170': 'CO',
  '178': 'CG',
  '180': 'CD',
  '188': 'CR',
  '384': 'CI',
  '191': 'HR',
  '192': 'CU',
  '196': 'CY',
  '203': 'CZ',
  '208': 'DK',
  '262': 'DJ',
  '214': 'DO',
  '218': 'EC',
  '818': 'EG',
  '222': 'SV',
  '226': 'GQ',
  '232': 'ER',
  '233': 'EE',
  '231': 'ET',
  '238': 'FK',
  '242': 'FJ',
  '246': 'FI',
  '250': 'FR',
  '266': 'GA',
  '270': 'GM',
  '268': 'GE',
  '276': 'DE',
  '288': 'GH',
  '300': 'GR',
  '304': 'GL',
  '320': 'GT',
  '324': 'GN',
  '624': 'GW',
  '328': 'GY',
  '332': 'HT',
  '340': 'HN',
  '348': 'HU',
  '352': 'IS',
  '356': 'IN',
  '360': 'ID',
  '364': 'IR',
  '368': 'IQ',
  '372': 'IE',
  '376': 'IL',
  '380': 'IT',
  '388': 'JM',
  '392': 'JP',
  '400': 'JO',
  '398': 'KZ',
  '404': 'KE',
  '408': 'KP',
  '410': 'KR',
  '414': 'KW',
  '417': 'KG',
  '418': 'LA',
  '428': 'LV',
  '422': 'LB',
  '426': 'LS',
  '430': 'LR',
  '434': 'LY',
  '440': 'LT',
  '442': 'LU',
  '807': 'MK',
  '450': 'MG',
  '454': 'MW',
  '458': 'MY',
  '466': 'ML',
  '478': 'MR',
  '484': 'MX',
  '498': 'MD',
  '496': 'MN',
  '499': 'ME',
  '504': 'MA',
  '508': 'MZ',
  '104': 'MM',
  '516': 'NA',
  '524': 'NP',
  '528': 'NL',
  '540': 'NC',
  '554': 'NZ',
  '558': 'NI',
  '562': 'NE',
  '566': 'NG',
  '578': 'NO',
  '512': 'OM',
  '586': 'PK',
  '275': 'PS',
  '591': 'PA',
  '598': 'PG',
  '600': 'PY',
  '604': 'PE',
  '608': 'PH',
  '616': 'PL',
  '620': 'PT',
  '630': 'PR',
  '634': 'QA',
  '642': 'RO',
  '643': 'RU',
  '646': 'RW',
  '682': 'SA',
  '686': 'SN',
  '688': 'RS',
  '694': 'SL',
  '702': 'SG',
  '703': 'SK',
  '705': 'SI',
  '090': 'SB',
  '706': 'SO',
  '710': 'ZA',
  '728': 'SS',
  '724': 'ES',
  '144': 'LK',
  '729': 'SD',
  '740': 'SR',
  '748': 'SZ',
  '752': 'SE',
  '756': 'CH',
  '760': 'SY',
  '158': 'TW',
  '762': 'TJ',
  '834': 'TZ',
  '764': 'TH',
  '626': 'TL',
  '768': 'TG',
  '780': 'TT',
  '788': 'TN',
  '792': 'TR',
  '795': 'TM',
  '800': 'UG',
  '804': 'UA',
  '784': 'AE',
  '826': 'GB',
  '840': 'US',
  '858': 'UY',
  '860': 'UZ',
  '548': 'VU',
  '862': 'VE',
  '704': 'VN',
  '732': 'EH',
  '887': 'YE',
  '894': 'ZM',
  '716': 'ZW',
  '344': 'HK',
  '446': 'MO',
};

let worldMapRegistered = false;

export interface WorldGeometry {
  type: 'Polygon' | 'MultiPolygon';
  coordinates: unknown;
}

export interface WorldFeatureCollection {
  type: 'FeatureCollection';
  features: Array<{
    type: 'Feature';
    id?: string | number;
    properties: { name: string; [key: string]: unknown };
    geometry: WorldGeometry;
  }>;
}

type LonLat = [number, number];

function clipRingMinLon(ring: LonLat[], minLon: number): LonLat[] {
  if (ring.length === 0) return [];
  const out: LonLat[] = [];
  for (let i = 0; i < ring.length; i++) {
    const cur = ring[i];
    const prev = ring[(i - 1 + ring.length) % ring.length];
    const curIn = cur[0] >= minLon;
    const prevIn = prev[0] >= minLon;
    if (curIn !== prevIn && cur[0] !== prev[0]) {
      const t = (minLon - prev[0]) / (cur[0] - prev[0]);
      out.push([minLon, prev[1] + t * (cur[1] - prev[1])]);
    }
    if (curIn) {
      out.push(cur);
    }
  }
  return out;
}

function clipRingMaxLon(ring: LonLat[], maxLon: number): LonLat[] {
  if (ring.length === 0) return [];
  const out: LonLat[] = [];
  for (let i = 0; i < ring.length; i++) {
    const cur = ring[i];
    const prev = ring[(i - 1 + ring.length) % ring.length];
    const curIn = cur[0] <= maxLon;
    const prevIn = prev[0] <= maxLon;
    if (curIn !== prevIn && cur[0] !== prev[0]) {
      const t = (maxLon - prev[0]) / (cur[0] - prev[0]);
      out.push([maxLon, prev[1] + t * (cur[1] - prev[1])]);
    }
    if (curIn) {
      out.push(cur);
    }
  }
  return out;
}

function closeLonLatRing(pts: LonLat[]): LonLat[] {
  if (pts.length < 3) return [];
  const first = pts[0];
  const last = pts[pts.length - 1];
  if (first[0] === last[0] && first[1] === last[1]) {
    return pts.length >= 4 ? pts : [];
  }
  return [...pts, [first[0], first[1]]];
}

function splitAntimeridianRing(rawRing: LonLat[]): LonLat[][] {
  if (rawRing.length < 4) return [];
  const open =
    rawRing[0][0] === rawRing[rawRing.length - 1][0] && rawRing[0][1] === rawRing[rawRing.length - 1][1]
      ? rawRing.slice(0, -1)
      : rawRing;
  if (open.length < 3) return [];

  let hasJump = false;
  for (let i = 0; i < open.length; i++) {
    const next = open[(i + 1) % open.length];
    if (Math.abs(next[0] - open[i][0]) > 180) {
      hasJump = true;
      break;
    }
  }
  if (!hasJump) {
    return [rawRing];
  }

  const unwrapped: LonLat[] = [[open[0][0], open[0][1]]];
  for (let i = 1; i < open.length; i++) {
    const prevLon = unwrapped[i - 1][0];
    let lon = open[i][0];
    while (lon - prevLon > 180) lon -= 360;
    while (lon - prevLon < -180) lon += 360;
    unwrapped.push([lon, open[i][1]]);
  }

  let minLon = Infinity;
  let maxLon = -Infinity;
  for (const [lon] of unwrapped) {
    if (lon < minLon) minLon = lon;
    if (lon > maxLon) maxLon = lon;
  }

  const kStart = Math.floor((minLon + 180) / 360);
  const kEnd = Math.floor((maxLon + 180) / 360);
  const pieces: LonLat[][] = [];

  for (let k = kStart; k <= kEnd; k++) {
    const left = k * 360 - 180;
    const right = k * 360 + 180;
    const clipped = clipRingMaxLon(clipRingMinLon(unwrapped, left), right);
    if (clipped.length < 3) continue;

    const shifted: LonLat[] = clipped.map(([lon, lat]) => [
      Math.max(-180, Math.min(180, lon - k * 360)),
      lat,
    ]);
    let sMin = Infinity;
    let sMax = -Infinity;
    for (const [lon] of shifted) {
      if (lon < sMin) sMin = lon;
      if (lon > sMax) sMax = lon;
    }
    if (sMax - sMin <= 1e-6) continue;

    const closed = closeLonLatRing(shifted);
    if (closed.length >= 4) {
      pieces.push(closed);
    }
  }

  return pieces;
}

function splitAntimeridianPolygon(polygon: LonLat[][]): LonLat[][][] {
  if (polygon.length === 0) return [];
  const outerPieces = splitAntimeridianRing(polygon[0]);
  if (outerPieces.length === 0) return [];
  if (outerPieces.length === 1 && polygon.length === 1) {
    return [[outerPieces[0]]];
  }
  const holes = polygon.slice(1).flatMap((ring) => splitAntimeridianRing(ring));
  if (outerPieces.length === 1) {
    return [[outerPieces[0], ...holes]];
  }
  return outerPieces.map((outer) => [outer]);
}

function normalizeGeometry(geom: WorldGeometry): WorldGeometry {
  if (geom.type === 'Polygon') {
    const polys = splitAntimeridianPolygon(geom.coordinates as LonLat[][]);
    if (polys.length === 1) {
      return { type: 'Polygon', coordinates: polys[0] };
    }
    return { type: 'MultiPolygon', coordinates: polys };
  }
  if (geom.type === 'MultiPolygon') {
    const rawPolys = geom.coordinates as LonLat[][][];
    const polys = rawPolys.flatMap((poly) => splitAntimeridianPolygon(poly));
    return { type: 'MultiPolygon', coordinates: polys };
  }
  return geom;
}

export function buildWorldGeoJson(): WorldFeatureCollection {
  const topology = countriesAtlas as unknown as Parameters<typeof feature>[0] & {
    objects: { countries: Parameters<typeof feature>[1] };
  };
  const geo = feature(topology, topology.objects.countries) as unknown as WorldFeatureCollection;
  const cleaned: WorldFeatureCollection['features'] = [];
  for (const feat of geo.features) {
    const rawId = feat.id !== undefined && feat.id !== null ? String(feat.id).padStart(3, '0') : '';
    const alpha2 = ISO_NUM_TO_ALPHA2[rawId];
    if (rawId === '010' || alpha2 === 'AQ') {
      continue;
    }
    if (!feat.properties) {
      feat.properties = { name: '' };
    }
    feat.properties.name = alpha2 || String(feat.properties.name || rawId || '');
    feat.geometry = normalizeGeometry(feat.geometry);
    cleaned.push(feat);
  }
  geo.features = cleaned;
  return geo;
}

export function ensureWorldMapRegistered(
  echartsApi: Pick<typeof echartsCore, 'registerMap'> & Partial<Pick<typeof echartsCore, 'getMap'>>,
): void {
  if (worldMapRegistered) return;
  if (typeof echartsApi.getMap === 'function' && echartsApi.getMap('mihub-world')) {
    worldMapRegistered = true;
    return;
  }
  echartsApi.registerMap('mihub-world', buildWorldGeoJson() as unknown as Parameters<typeof echartsCore.registerMap>[1]);
  worldMapRegistered = true;
}

export function countryCodeToFlag(code?: string): string {
  const norm = (code || '').trim().toUpperCase();
  if (!/^[A-Z]{2}$/.test(norm)) return '';
  return String.fromCodePoint(0x1f1e6 + (norm.charCodeAt(0) - 65), 0x1f1e6 + (norm.charCodeAt(1) - 65));
}

const displayNamesCache = new Map<string, Intl.DisplayNames>();

export function getCountryDisplayName(code?: string, fallbackName?: string, locale = 'zh-CN'): string {
  const norm = (code || '').trim().toUpperCase();
  if (/^[A-Z]{2}$/.test(norm) && typeof Intl !== 'undefined' && typeof Intl.DisplayNames === 'function') {
    try {
      let formatter = displayNamesCache.get(locale);
      if (!formatter) {
        formatter = new Intl.DisplayNames([locale], { type: 'region' });
        displayNamesCache.set(locale, formatter);
      }
      const localized = formatter.of(norm);
      if (localized) return localized;
    } catch {
      // Fallback below
    }
  }
  return fallbackName || norm || 'Unknown';
}
