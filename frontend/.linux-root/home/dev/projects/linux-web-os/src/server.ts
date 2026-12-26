import http from 'node:http';

const PORT = Number(process.env.PORT ?? 8080);

const server = http.createServer((req, res) => {
  if (req.url === '/health') {
    res.writeHead(200, { 'Content-Type': 'application/json' });
    res.end(JSON.stringify({ status: 'ok', uptime: process.uptime() }));
    return;
  }

  res.writeHead(200, { 'Content-Type': 'text/plain; charset=utf-8' });
  res.end('Linux Bridge Agent Ready');
});

server.listen(PORT, '0.0.0.0', () => {
  console.log(`Agent listening on :${PORT}`);
});
