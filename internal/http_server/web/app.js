const form = document.querySelector('#shorten-form');
const submit = document.querySelector('#submit');
const error = document.querySelector('#error');
const result = document.querySelector('#result');
const resultUrl = document.querySelector('#result-url');
const expiration = document.querySelector('#result-expiration');
const copyStatus = document.querySelector('#copy-status');

form.addEventListener('submit', async (event) => {
  event.preventDefault();
  error.hidden = true;
  result.hidden = true;
  copyStatus.textContent = '';
  submit.disabled = true;
  submit.textContent = 'Creating link...';
  const payload = { url: document.querySelector('#url').value.trim() };
  const expiresIn = document.querySelector('#expires').value;
  if (expiresIn) payload.expires_in = expiresIn;
  try {
    const response = await fetch('/url-shorten', {
      method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(payload)
    });
    const data = await response.json();
    if (!response.ok) throw new Error(data.error || 'Could not create the link. Please try again.');
    const shortUrl = new URL(data.url);
    if (!['http:', 'https:'].includes(shortUrl.protocol)) throw new Error('The server returned an invalid link.');
    resultUrl.href = shortUrl.href;
    resultUrl.textContent = data.url;
    const code = shortUrl.pathname.split('/').filter(Boolean).pop();
    document.querySelector('#statistics-link').href = `/pages/statistics?code=${encodeURIComponent(code)}`;
    expiration.textContent = data.expires_at ? `Expires ${new Date(data.expires_at).toLocaleString()}` : 'Does not expire';
    result.hidden = false;
  } catch (err) {
    error.textContent = err instanceof TypeError ? 'Could not reach the server. Please try again.' : err.message;
    error.hidden = false;
  } finally {
    submit.disabled = false;
    submit.textContent = 'Shorten link';
  }
});

document.querySelector('#copy').addEventListener('click', async () => {
  try {
    await navigator.clipboard.writeText(resultUrl.href);
    copyStatus.textContent = 'Link copied.';
  } catch {
    copyStatus.textContent = 'Could not copy the link. Select it above to copy it.';
  }
});
