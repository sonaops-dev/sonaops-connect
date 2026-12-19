// Contract strings are always serialized as literals. Only static code can
// substitute environment variables or values computed from the exact payload.
export function compiledExamples(
  target: string,
  fields: Record<string, string>,
  method: string,
  body: string,
  raw: boolean,
  socket: boolean,
) {
  const q = JSON.stringify
  const origin = q(socket ? 'WEBSOCKET_ORIGIN' : 'API_ORIGIN')
  const digest = Object.hasOwn(fields, 'Content-Digest')
  const headers = (setter: string, env: string, hash: string, indent: string, ending = ';') =>
    Object.entries(fields)
      .map(([name, value]) => {
        const expr =
          name === 'Content-Digest'
            ? hash
            : name === 'Idempotency-Key'
              ? env + '("IDEMPOTENCY_KEY")'
              : q(value)
        return indent + setter + '(' + q(name) + ', ' + expr + ')' + ending
      })
      .join('\n')
  const go = `package main

import (
    "net/http"
    "os"
    "time"${socket ? '\n    "context"\n    "github.com/coder/websocket"' : '\n    "io"'}${body && !socket ? '\n    "bytes"' : ''}${digest ? '\n    "crypto/sha256"\n    "encoding/base64"' : ''}
)

func check(err error) {
    if err != nil { panic(err) }
}
func env(name string) string {
    value := os.Getenv(name)
    if value == "" { panic(name) }
    return value
}
func main() {
    client := &http.Client{
        CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
        Transport: &http.Transport{ResponseHeaderTimeout: 30 * time.Second},
    }
    url := env(${origin}) + ${q(target)}
    h := make(http.Header)
    h.Set("Authorization", "Bearer "+env("ACCESS_TOKEN"))
${raw ? '    payload, err := os.ReadFile("body.bin")\n    check(err)\n' : body && !socket ? '    payload := []byte(' + q(body) + ')\n' : ''}${digest ? '    sum := sha256.Sum256(payload)\n' : ''}${headers('h.Set', 'env', '"sha-256=:"+base64.StdEncoding.EncodeToString(sum[:])+":"', '    ', '')}
${
  socket
    ? `    ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
    defer cancel()
    ws, _, err := websocket.Dial(ctx, url, &websocket.DialOptions{HTTPHeader:h, HTTPClient:client})
    check(err)
    defer ws.CloseNow()
    check(ws.Write(ctx, websocket.MessageText, []byte(${q(body)})))
    _, data, err := ws.Read(ctx)
    check(err)
    _, err = os.Stdout.Write(data)
    check(err)
    check(ws.Close(websocket.StatusNormalClosure, ""))`
    : `    req, err := http.NewRequest(${q(method)}, url, ${body ? 'bytes.NewReader(payload)' : 'nil'})
    check(err)
    req.Header = h
    res, err := client.Do(req)
    check(err)
    defer res.Body.Close()
    if res.StatusCode / 100 != 2 { panic(http.StatusText(res.StatusCode)) }
    _, err = io.Copy(os.Stdout, res.Body)
    check(err)`
}
}`
  const java = `import java.net.URI;
import java.net.http.*;
import java.nio.file.*;
import java.nio.charset.StandardCharsets;
import java.util.concurrent.*;

class Client {
    static String env(String name) {
        return java.util.Objects.requireNonNull(System.getenv(name), name);
    }
    public static void main(String[] args) throws Exception {
        var url = URI.create(env(${origin}) + ${q(target)});
        var client = HttpClient.newHttpClient();
        var builder = ${socket ? 'client.newWebSocketBuilder()' : 'HttpRequest.newBuilder(url)'};
        builder.header("Authorization", "Bearer " + env("ACCESS_TOKEN"));
${raw ? '        var payload = Files.readAllBytes(Path.of("body.bin"));\n' : body && !socket ? '        var payload = ' + q(body) + '.getBytes(StandardCharsets.UTF_8);\n' : ''}${headers('builder.header', 'env', '"sha-256=:" + java.util.Base64.getEncoder().encodeToString(java.security.MessageDigest.getInstance("SHA-256").digest(payload)) + ":"', '        ')}
${
  socket
    ? `        var received = new CompletableFuture<Void>();
        var ws = builder.buildAsync(url, new WebSocket.Listener() {
            public CompletionStage<?> onText(WebSocket s, CharSequence data, boolean last) {
                System.out.print(data);
                if (last) received.complete(null);
                s.request(1);
                return null;
            }
            public void onError(WebSocket s, Throwable error) { received.completeExceptionally(error); }
        }).get(30, TimeUnit.SECONDS);
        try {
            ws.sendText(${q(body)}, true).join();
            received.get(30, TimeUnit.SECONDS);
            ws.sendClose(WebSocket.NORMAL_CLOSURE, "").join();
        } finally { ws.abort(); }`
    : `        var request = builder.method(${q(method)}, HttpRequest.BodyPublishers.${body ? 'ofByteArray(payload)' : 'noBody()'}).build();
        var response = client.send(request, HttpResponse.BodyHandlers.ofInputStream());
        try (var stream = response.body()) {
            if (response.statusCode() / 100 != 2) throw new IllegalStateException("HTTP " + response.statusCode());
            stream.transferTo(System.out);
        }`
}
    }
}`
  const csharp = `using System;
using System.IO;
using System.Net.Http;
using System.Net.WebSockets;
using System.Text;
using System.Threading;

static string Env(string name) => Environment.GetEnvironmentVariable(name) ?? throw new Exception(name);
var url = new Uri(Env(${origin}) + ${q(target)});
using var handler = new SocketsHttpHandler { AllowAutoRedirect = false };
${
  socket
    ? `using var invoker = new HttpMessageInvoker(handler);
using var ws = new ClientWebSocket();
ws.Options.SetRequestHeader("Authorization", "Bearer " + Env("ACCESS_TOKEN"));
${headers('ws.Options.SetRequestHeader', 'Env', '', '')}
using var timeout = new CancellationTokenSource(TimeSpan.FromSeconds(30));
var token = timeout.Token;
await ws.ConnectAsync(url, invoker, token);
await ws.SendAsync(Encoding.UTF8.GetBytes(${q(body)}).AsMemory(), WebSocketMessageType.Text, true, token);
var buffer = new byte[8192];
using var output = Console.OpenStandardOutput();
while (true) {
    var frame = await ws.ReceiveAsync(buffer.AsMemory(), token);
    if (frame.MessageType == WebSocketMessageType.Close) throw new IOException("Closed before response");
    await output.WriteAsync(buffer.AsMemory(0, frame.Count), token);
    if (frame.EndOfMessage) break;
}
await ws.CloseAsync(WebSocketCloseStatus.NormalClosure, "", token);`
    : `using var client = new HttpClient(handler);
using var request = new HttpRequestMessage(new HttpMethod(${q(method)}), url);
request.Headers.Add("Authorization", "Bearer " + Env("ACCESS_TOKEN"));
${body ? 'var payload = ' + (raw ? 'await File.ReadAllBytesAsync("body.bin")' : 'Encoding.UTF8.GetBytes(' + q(body) + ')') + ';\nrequest.Content = new ByteArrayContent(payload);\n' : ''}${headers('request.Headers.Add', 'Env', '"sha-256=:" + Convert.ToBase64String(System.Security.Cryptography.SHA256.HashData(payload)) + ":"', '').replaceAll('request.Headers.Add("Content-', 'request.Content!.Headers.Add("Content-')}
using var response = await client.SendAsync(request, HttpCompletionOption.ResponseHeadersRead);
response.EnsureSuccessStatusCode();
await response.Content.CopyToAsync(Console.OpenStandardOutput());`
}`
  return { go, java, csharp }
}
