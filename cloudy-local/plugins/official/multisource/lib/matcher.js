'use strict';

function cleanHtml(text) {
  return String(text || '')
    .replace(/<em[^>]*>/gi, '')
    .replace(/<\/em>/gi, '')
    .replace(/<[^>]+>/g, '')
    .replace(/&amp;/g, '&')
    .replace(/&lt;/g, '<')
    .replace(/&gt;/g, '>')
    .replace(/&quot;/g, '"')
    .replace(/&#39;|&apos;/g, "'")
    .replace(/&nbsp;/g, ' ')
    .replace(/\s+/g, ' ')
    .trim();
}

function foldText(text) {
  return cleanHtml(text)
    .toLowerCase()
    .replace(/[（(\[【][^)）\]】]*[)）\]】]/g, '')
    .replace(/[\s\u3000\-_·,，.。!！?？:：;；'"`~～《》「」『』/／\\]+/g, '');
}

function scoreTrackCandidate(cand, targetTitle, targetArtists, targetDurationMs) {
  var score = 0;
  var candFold = foldText(cand && cand.name);
  var wantFold = foldText(targetTitle);
  if (!candFold || !wantFold) return 0;

  if (candFold === wantFold) {
    score += 60;
  } else if (candFold.indexOf(wantFold) >= 0 || wantFold.indexOf(candFold) >= 0) {
    score += 32;
  }

  var candArtists = (Array.isArray(cand.artists) ? cand.artists : []).map(foldText).filter(Boolean);
  var wantArtists = (Array.isArray(targetArtists) ? targetArtists : []).map(foldText).filter(Boolean);
  var artistMatch = false;
  for (var i = 0; i < wantArtists.length && !artistMatch; i++) {
    for (var j = 0; j < candArtists.length; j++) {
      if (candArtists[j].indexOf(wantArtists[i]) >= 0 || wantArtists[i].indexOf(candArtists[j]) >= 0) {
        artistMatch = true;
        break;
      }
    }
  }
  if (artistMatch) score += 25;

  var dur = Number(cand && cand.durationMs) || 0;
  var wantDur = Number(targetDurationMs) || 0;
  if (dur > 0 && wantDur > 0) {
    var gap = Math.abs(dur - wantDur);
    if (gap <= 2000) score += 15;
    else if (gap <= 5000) score += 8;
    else if (gap > 15000) score -= 20;
  }
  return score;
}

exports.cleanHtml = cleanHtml;
exports.foldText = foldText;
exports.scoreTrackCandidate = scoreTrackCandidate;
