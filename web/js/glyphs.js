/* Aircraft glyphs of the map: coloured top-down silhouettes drawn nose up on a 48x48 grid, so the caller rotates them
 * by the track. They are the same drawings as the host application's live map (that copy is the reference; a test of
 * the host keeps this file in step, comments aside), so an aircraft looks the same on both maps.
 *
 *   acGlyphKind(ac)            the family of a record ("airliner" when nothing tells otherwise)
 *   acGlyphSVG(kind, size, t)  the SVG text; t is an optional colour that replaces the livery
 *   acGlyphRotates(kind)       false for a fixed station, which keeps its pin upright
 *
 * Plain global declarations (no module system: the page has no build step). */

const AC_LIVERY = {
  airliner: '#1f78d1',
  heavy:    '#0e3f73',
  jet:      '#d23b2e',
  light:    '#27ae60',
  glider:   '#11b0a0',
  heli:     '#f39c12',
  balloon:  '#9b30c4',
  drone:    '#ff5a8a',
  operator: '#c9346b',
  rocket:   '#ff7a18',
  ground:   '#e6b800',
};

function acCategoryFromCode(code) {
  switch ((code || '').toUpperCase()) {
    case 'A7': return 'heli';
    case 'B1': return 'glider';
    case 'B2': return 'balloon';
    case 'B4': return 'light';
    case 'B6': return 'drone';
    case 'B7': return 'rocket';
    case 'C1': case 'C2': case 'C3': return 'ground';
    case 'A1': return 'light';
    case 'A2': return 'airliner';
    case 'A3': return 'airliner';
    case 'A4': return 'airliner';
    case 'A5': return 'heavy';
    case 'A6': return 'jet';
    default:   return 'airliner';
  }
}

function acGlyphKind(ac) {
  if (!ac) return 'airliner';
  const cls = ac.target_class || '';
  if (cls === 'uas_operator') return 'operator';
  if (cls === 'uas' || cls === 'uas_unidentified') return 'drone';
  const icao = ac.icao || ac.icao_address || '';
  if (icao.startsWith('~@')) return 'operator';
  return acCategoryFromCode(ac.emitter_category);
}

function acGlyphRotates(kind) {
  return kind !== 'operator';
}

function acGlyphSVG(kind, size, tint) {
  const uid = 'r' + Math.random().toString(36).slice(2, 8);
  const liv = tint ? tint : (AC_LIVERY[kind] || AC_LIVERY.airliner);
  const edge = '#2a2f36';
  const canopy = '#22303c';
  const defs = `<defs>
    <linearGradient id="${uid}body" x1="0" y1="0" x2="1" y2="0">
      <stop offset="0" stop-color="#c4ccd4"/><stop offset=".18" stop-color="#f4f7fa"/><stop offset=".5" stop-color="#ffffff"/><stop offset=".82" stop-color="#eef2f6"/><stop offset="1" stop-color="#bcc4cd"/>
    </linearGradient>
    <linearGradient id="${uid}wing" x1="0" y1="0" x2="1" y2="0">
      <stop offset="0" stop-color="#b3bcc6"/><stop offset=".5" stop-color="#fbfdff"/><stop offset="1" stop-color="#aab4be"/>
    </linearGradient>
    <linearGradient id="${uid}liv" x1="0" y1="0" x2="1" y2="0">
      <stop offset="0" stop-color="${liv}" stop-opacity=".75"/><stop offset=".5" stop-color="${liv}"/><stop offset="1" stop-color="${liv}" stop-opacity=".75"/>
    </linearGradient>
    <linearGradient id="${uid}eng" x1="0" y1="0" x2="1" y2="0">
      <stop offset="0" stop-color="#6b7682"/><stop offset=".4" stop-color="#cfd6dd"/><stop offset="1" stop-color="#5c6671"/>
    </linearGradient>
    <radialGradient id="${uid}spec" cx=".35" cy=".22" r=".7">
      <stop offset="0" stop-color="#ffffff" stop-opacity=".85"/><stop offset=".5" stop-color="#ffffff" stop-opacity=".15"/><stop offset="1" stop-color="#ffffff" stop-opacity="0"/>
    </radialGradient>
  </defs>`;
  const BODY = `url(#${uid}body)`, WING = `url(#${uid}wing)`, LIV = `url(#${uid}liv)`, ENG = `url(#${uid}eng)`, SPEC = `url(#${uid}spec)`;
  const wrap = (inner) => `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 48 48" width="${size}" height="${size}">${defs}${inner}</svg>`;
  switch (kind) {
    case 'heavy':
      return wrap(`
        <g stroke="${edge}" stroke-width=".9" stroke-linejoin="round">
          <path d="M24 18 L47 30 L47 33.5 L24 26 L1 33.5 L1 30 Z" fill="${WING}"/>
          <path d="M24 38 L34.5 43 L34.5 45 L24 43 L13.5 45 L13.5 43 Z" fill="${WING}"/>
          <path d="M24 2 C26.4 2 28.2 5.5 28.2 11 L28.2 41 C28.2 45.5 26.4 47.5 24 47.5 C21.6 47.5 19.8 45.5 19.8 41 L19.8 11 C19.8 5.5 21.6 2 24 2 Z" fill="${BODY}"/>
        </g>
        <rect x="20.8" y="13" width="6.4" height="25" fill="${LIV}" opacity=".92"/>
        <g stroke="${edge}" stroke-width=".5">
          <rect x="8.4" y="26" width="3.9" height="6.8" rx="1.7" fill="${ENG}"/>
          <rect x="14.7" y="24" width="3.9" height="6.8" rx="1.7" fill="${ENG}"/>
          <rect x="29.4" y="24" width="3.9" height="6.8" rx="1.7" fill="${ENG}"/>
          <rect x="35.7" y="26" width="3.9" height="6.8" rx="1.7" fill="${ENG}"/>
        </g>
        <ellipse cx="24" cy="7.4" rx="2.4" ry="3.2" fill="${canopy}"/>
        <ellipse cx="22.3" cy="16" rx="3.6" ry="13" fill="${SPEC}"/>`);
    case 'light':
      return wrap(`
        <circle cx="24" cy="5.5" r="6.5" fill="#5a6675" fill-opacity=".10"/>
        <g stroke="#3a4a57" stroke-width="1.5" stroke-linecap="round" opacity=".85">
          <line x1="18.2" y1="5.5" x2="29.8" y2="5.5"/>
        </g>
        <g stroke="${edge}" stroke-width=".9" stroke-linejoin="round">
          <path d="M3 17 L45 17 L45 21.5 L27 22 L27 23 L21 23 L21 22 L3 21.5 Z" fill="${WING}"/>
          <path d="M13 39 L35 39 L35 41.8 L24 42 L13 41.8 Z" fill="${WING}"/>
          <path d="M24 7 C26 7 27.2 9 27.4 13 C27.6 17 27.2 22 26.6 30 L25.6 41.5 C25.4 43.4 24.8 44 24 44 C23.2 44 22.6 43.4 22.4 41.5 L21.4 30 C20.8 22 20.4 17 20.6 13 C20.8 9 22 7 24 7 Z" fill="${BODY}"/>
          <ellipse cx="24" cy="6.4" rx="1.9" ry="2.2" fill="#cfd6dd"/>
        </g>
        <path d="M24 38 L25 44 L23 44 Z" fill="${canopy}"/>
        <rect x="21.6" y="14" width="4.8" height="6" rx="1.4" fill="${canopy}" opacity=".9"/>
        <rect x="22" y="22" width="4" height="14" fill="${LIV}" opacity=".85"/>
        <ellipse cx="22.6" cy="20" rx="2.2" ry="9" fill="${SPEC}"/>`);
    case 'jet':
      return wrap(`
        <g stroke="${edge}" stroke-width=".85" stroke-linejoin="round">
          <path d="M24 18 L43 31 L43 33.6 L24 28 L5 33.6 L5 31 Z" fill="${WING}"/>
          <path d="M24 36 L33 41.5 L33 43.4 L24 40.4 L15 43.4 L15 41.5 Z" fill="${WING}"/>
          <path d="M24 2 C25 2 25.8 4.5 26 8 L26.4 17 L27 30 L27.4 38 L29.2 43.5 L26.6 43.5 L25.4 39.5 L24 39.5 L22.6 39.5 L21.4 43.5 L18.8 43.5 L20.6 38 L21 30 L21.6 17 L22 8 C22.2 4.5 23 2 24 2 Z" fill="${BODY}"/>
        </g>
        <rect x="22.3" y="37" width="1.5" height="6" rx=".6" fill="${canopy}"/>
        <rect x="24.2" y="37" width="1.5" height="6" rx=".6" fill="${canopy}"/>
        <path d="M24 9 L24.8 17 L25 30 L24 37 L23 30 L23.2 17 Z" fill="${LIV}" opacity=".9"/>
        <ellipse cx="24" cy="9.5" rx="1.7" ry="3.4" fill="${canopy}"/>
        <ellipse cx="23.2" cy="13" rx="1.5" ry="6" fill="${SPEC}"/>`);
    case 'heli':
      return wrap(`
        <circle cx="22" cy="18" r="18.5" fill="${liv}" fill-opacity=".10" stroke="${liv}" stroke-width=".7" stroke-opacity=".45"/>
        <g stroke="${edge}" stroke-width=".9" stroke-linejoin="round">
          <g stroke="#3a4a57" stroke-width="1.6" stroke-linecap="round">
            <line x1="15.5" y1="11" x2="15.5" y2="27"/>
            <line x1="28.5" y1="11" x2="28.5" y2="27"/>
          </g>
          <path d="M22.6 24 L22.6 40 L20 43 L20 44.4 L23.4 43 L24.6 43 L24.6 40 L24.2 24 Z" fill="${BODY}"/>
          <path d="M20 41 L18 39 L18.6 43.6 Z" fill="${canopy}"/>
          <path d="M22 9 C27.5 9 30.5 13 30.5 18.5 C30.5 24 27 27.5 22 27.5 C17 27.5 13.5 24 13.5 18.5 C13.5 13 16.5 9 22 9 Z" fill="${BODY}"/>
        </g>
        <ellipse cx="22" cy="18.5" rx="5" ry="6.5" fill="${LIV}" opacity=".8"/>
        <ellipse cx="22" cy="13.5" rx="4.2" ry="2.8" fill="${canopy}"/>
        <g stroke="${canopy}" stroke-width="1.5" stroke-linecap="round" opacity=".9">
          <line x1="6" y1="18" x2="38" y2="18"/>
          <line x1="22" y1="3" x2="22" y2="33"/>
          <line x1="11" y1="7" x2="33" y2="29"/>
          <line x1="33" y1="7" x2="11" y2="29"/>
        </g>
        <circle cx="22" cy="18" r="2.1" fill="#3a4a57" stroke="${edge}" stroke-width=".6"/>
        <ellipse cx="19.5" cy="16" rx="2.2" ry="5" fill="${SPEC}"/>`);
    case 'glider':
      return wrap(`
        <g stroke="${edge}" stroke-width=".75" stroke-linejoin="round">
          <path d="M24 17.5 L2 19.4 C1 19.5 1 20.6 2 20.8 L24 21 L46 20.8 C47 20.6 47 19.5 46 19.4 Z" fill="${WING}"/>
          <path d="M16.5 40 L31.5 40 L31.5 42 L24 42.4 L16.5 42 Z" fill="${WING}"/>
          <path d="M24 4 C25 4 25.7 6 25.8 9.5 L26 20 L25.6 33 L25 41.5 C24.9 43.2 24.5 44 24 44 C23.5 44 23.1 43.2 23 41.5 L22.4 33 L22 20 L22.2 9.5 C22.3 6 23 4 24 4 Z" fill="${BODY}"/>
        </g>
        <path d="M24 36 L24.7 41 L23.3 41 Z" fill="${canopy}"/>
        <rect x="22.7" y="13" width="2.6" height="22" fill="${LIV}" opacity=".82"/>
        <ellipse cx="24" cy="7.6" rx="1.5" ry="2.6" fill="${canopy}"/>
        <ellipse cx="23.3" cy="15" rx="1.5" ry="11" fill="${SPEC}"/>`);
    case 'balloon':
      return wrap(`
        <defs>
          <radialGradient id="${uid}env" cx=".38" cy=".30" r=".75">
            <stop offset="0" stop-color="#ffffff" stop-opacity=".55"/><stop offset=".4" stop-color="${liv}"/><stop offset="1" stop-color="${liv}"/>
          </radialGradient>
        </defs>
        <path d="M24 2.5 C34 2.5 41 10.5 41 20.5 C41 31 31 38 24 42 C17 38 7 31 7 20.5 C7 10.5 14 2.5 24 2.5 Z" fill="url(#${uid}env)" stroke="${edge}" stroke-width=".9"/>
        <g stroke="#ffffff" stroke-width=".8" stroke-opacity=".45" fill="none">
          <path d="M24 2.5 C24 18 24 32 24 42"/>
          <path d="M15.5 4 C12 16 14 30 21 41"/>
          <path d="M32.5 4 C36 16 34 30 27 41"/>
        </g>
        <path d="M19.5 40 L28.5 40 L27 46 L21 46 Z" fill="#7a5230" stroke="${edge}" stroke-width=".6"/>`);
    case 'operator':
      return wrap(`
        <g stroke="${edge}" stroke-width="2" stroke-linecap="round">
          <line x1="14" y1="17" x2="8" y2="5"/>
          <line x1="34" y1="17" x2="40" y2="5"/>
        </g>
        <g fill="${ENG}" stroke="${edge}" stroke-width=".8">
          <circle cx="8" cy="5" r="2.6"/><circle cx="40" cy="5" r="2.6"/>
        </g>
        <rect x="9" y="16" width="30" height="20" rx="5" fill="${BODY}" stroke="${edge}" stroke-width="1"/>
        <rect x="18" y="19" width="12" height="8" rx="1.8" fill="#22303c" stroke="${edge}" stroke-width=".6"/>
        <rect x="10.5" y="33" width="27" height="2.6" rx="1.3" fill="${LIV}"/>
        <g fill="${liv}" stroke="${edge}" stroke-width=".8">
          <circle cx="15" cy="30" r="3.4"/><circle cx="33" cy="30" r="3.4"/>
        </g>
        <g fill="#ffffff" opacity=".55">
          <circle cx="15" cy="29" r="1.2"/><circle cx="33" cy="29" r="1.2"/>
        </g>
        <ellipse cx="17" cy="19.5" rx="4.5" ry="1.6" fill="#ffffff" opacity=".35"/>`);
    case 'drone':
      return wrap(`
        <g stroke="${edge}" stroke-width="2.4" stroke-linecap="round"><line x1="13" y1="13" x2="35" y2="35"/><line x1="35" y1="13" x2="13" y2="35"/></g>
        <g stroke="${liv}" stroke-width="1.4" stroke-linecap="round"><line x1="13" y1="13" x2="35" y2="35"/><line x1="35" y1="13" x2="13" y2="35"/></g>
        <g fill="${ENG}" stroke="${edge}" stroke-width="1"><circle cx="13" cy="13" r="6.6"/><circle cx="35" cy="13" r="6.6"/><circle cx="13" cy="35" r="6.6"/><circle cx="35" cy="35" r="6.6"/></g>
        <g fill="${liv}" opacity=".5"><circle cx="13" cy="13" r="3.2"/><circle cx="35" cy="13" r="3.2"/><circle cx="13" cy="35" r="3.2"/><circle cx="35" cy="35" r="3.2"/></g>
        <rect x="18" y="18" width="12" height="12" rx="3" fill="${BODY}" stroke="${edge}" stroke-width=".9"/>
        <rect x="20.5" y="20.5" width="7" height="7" rx="1.6" fill="${LIV}"/>
        <circle cx="22" cy="22" r="2" fill="#ffffff" opacity=".5"/>`);
    case 'rocket':
      return wrap(`
        <defs>
          <linearGradient id="${uid}rb" x1="0" y1="0" x2="1" y2="0">
            <stop offset="0" stop-color="#3a434d"/><stop offset=".5" stop-color="#8a96a3"/><stop offset="1" stop-color="#323a43"/>
          </linearGradient>
          <linearGradient id="${uid}fl" x1="0" y1="0" x2="0" y2="1">
            <stop offset="0" stop-color="#ffd24a"/><stop offset=".6" stop-color="${liv}"/><stop offset="1" stop-color="#c2410c" stop-opacity="0"/>
          </linearGradient>
        </defs>
        <path d="M21.5 33 L26.5 33 L24.5 44 L23.5 44 Z" fill="url(#${uid}fl)"/>
        <g stroke="${edge}" stroke-width=".9" stroke-linejoin="round">
          <path d="M16.2 27 L9.2 41 L18 35.4 Z" fill="${liv}"/>
          <path d="M31.8 27 L38.8 41 L30 35.4 Z" fill="${liv}"/>
          <path d="M24 2.5 C29.4 9 32 17.2 32 26.2 L24 32.6 L16 26.2 C16 17.2 18.6 9 24 2.5 Z" fill="url(#${uid}rb)"/>
        </g>
        <path d="M24 2.5 C26.6 6 28 11 28.6 16 L19.4 16 C20 11 21.4 6 24 2.5 Z" fill="${liv}" opacity=".55"/>
        <circle cx="24" cy="17" r="3.1" fill="#22303c" stroke="#aeb8c2" stroke-width=".7"/>
        <ellipse cx="22" cy="12" rx="1.7" ry="6" fill="#ffffff" opacity=".4"/>`);
    case 'ground':
      return wrap(`
        <g fill="#23292f" stroke="${edge}" stroke-width=".6">
          <rect x="11.5" y="13.5" width="4.5" height="6.5" rx="2"/>
          <rect x="32" y="13.5" width="4.5" height="6.5" rx="2"/>
          <rect x="11.5" y="28" width="4.5" height="6.5" rx="2"/>
          <rect x="32" y="28" width="4.5" height="6.5" rx="2"/>
        </g>
        <g stroke="${edge}" stroke-width=".9" stroke-linejoin="round">
          <rect x="15.5" y="9" width="17" height="32" rx="3.5" fill="${BODY}"/>
          <rect x="16.5" y="9.5" width="15" height="11" rx="2.6" fill="${LIV}" opacity=".95"/>
          <rect x="16.8" y="22" width="14.4" height="17.5" rx="2.4" fill="${LIV}" opacity=".55"/>
        </g>
        <rect x="18" y="10.5" width="12" height="5" rx="1.6" fill="#22303c"/>
        <g stroke="${edge}" stroke-width=".7" opacity=".5">
          <line x1="17.5" y1="27" x2="30.5" y2="27"/>
          <line x1="17.5" y1="31" x2="30.5" y2="31"/>
          <line x1="17.5" y1="35" x2="30.5" y2="35"/>
        </g>
        <circle cx="24" cy="18" r="1.7" fill="#ffcf3a" stroke="${edge}" stroke-width=".5"/>
        <ellipse cx="19" cy="12" rx="2" ry="6" fill="#ffffff" opacity=".22"/>`);
    case 'airliner':
    default:
      return wrap(`
        <g stroke="${edge}" stroke-width=".9" stroke-linejoin="round">
          <path d="M24 19 L46 30 L46 33.5 L24 26.5 L2 33.5 L2 30 Z" fill="${WING}"/>
          <path d="M24 38 L33 43 L33 45 L24 43 L15 45 L15 43 Z" fill="${WING}"/>
          <path d="M24 3 C26 3 27.6 6 27.6 11 L27.6 40 C27.6 44 26 46.5 24 46.5 C22 46.5 20.4 44 20.4 40 L20.4 11 C20.4 6 22 3 24 3 Z" fill="${BODY}"/>
        </g>
        <rect x="21.4" y="14" width="5.2" height="22" fill="${LIV}" opacity=".9"/>
        <rect x="13.4" y="26" width="3.9" height="6.6" rx="1.7" fill="${ENG}" stroke="${edge}" stroke-width=".5"/>
        <rect x="30.7" y="26" width="3.9" height="6.6" rx="1.7" fill="${ENG}" stroke="${edge}" stroke-width=".5"/>
        <ellipse cx="24" cy="8.2" rx="2.2" ry="3" fill="${canopy}"/>
        <ellipse cx="22.5" cy="16" rx="3.4" ry="12" fill="${SPEC}"/>`);
  }
}
