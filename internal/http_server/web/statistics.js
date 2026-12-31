const message = document.querySelector('#message');
const code = new URLSearchParams(location.search).get('code');

function showCounts(selector, counts, label) {
  const container = document.querySelector(selector);
  if (!counts.length) {
    container.textContent = 'No clicks yet.';
    return;
  }
  const table = document.createElement('table');
  const head = table.createTHead().insertRow();
  for (const text of [label, 'Clicks']) {
    const cell = document.createElement('th');
    cell.scope = 'col';
    cell.textContent = text;
    head.appendChild(cell);
  }
  const body = table.createTBody();
  for (const count of counts) {
    const row = body.insertRow();
    row.insertCell().textContent = count.label || 'Unknown';
    row.insertCell().textContent = count.total;
  }
  container.appendChild(table);
}

async function loadStatistics() {
  if (!code) {
    message.textContent = 'No link code was provided.';
    return;
  }
  try {
    const response = await fetch(`/links/${encodeURIComponent(code)}/stats`);
    const data = await response.json();
    if (!response.ok) throw new Error(data.error || 'Could not load statistics.');
    const url = new URL(data.url);
    if (!['http:', 'https:'].includes(url.protocol)) throw new Error('The server returned an invalid link.');
    const link = document.querySelector('#short-url');
    link.href = url.href;
    link.textContent = data.url;
    document.querySelector('#link-status').textContent = data.status;
    document.querySelector('#expiration').textContent = data.expires_at ? new Date(data.expires_at).toLocaleString() : 'Never';
    document.querySelector('#total').textContent = data.total_clicks;
    showCounts('#days', data.by_day, 'Day');
    showCounts('#devices', data.by_device, 'Device');
    message.hidden = true;
    document.querySelector('#stats').hidden = false;
  } catch (err) {
    message.textContent = err instanceof TypeError ? 'Could not reach the server. Please try again.' : err.message;
  }
}

loadStatistics();
