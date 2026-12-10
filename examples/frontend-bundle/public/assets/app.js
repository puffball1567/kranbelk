const greeting = document.getElementById('greeting');
fetch('/api/hello')
  .then(response => { if (!response.ok) throw new Error('Request failed'); return response.json(); })
  .then(data => { greeting.textContent = data.message; })
  .catch(() => { greeting.textContent = 'Could not load the greeting.'; });
