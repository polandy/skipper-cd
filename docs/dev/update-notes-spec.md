# Update notes

skipper will ask a local language model to extract steps from release notes.
This spec covers the client that talks to the model (`internal/llm`); nothing
calls it yet.

## Reading with a model

One chat request to an Ollama-compatible server: `POST <base>/api/chat` with
`Content-Type: application/json`. A trailing `/` on the base address is ignored.

```json
{
  "model": "<model>",
  "messages": [{ "role": "…", "content": "…" }],
  "format": { "…": "the JSON schema of the answer" },
  "stream": false,
  "think": false,
  "options": { "temperature": 0 }
}
```

Without a schema, `format` is left out. No other field is ever sent: the model
server is shared, and `keep_alive` or a model-loading option such as `num_ctx`
would unload or reload the model for everyone. Tools are never sent.

The answer is read up to 64 KB. Used fields: `message.content`,
`prompt_eval_count`, `eval_count`.

The client sets no time limit and does not retry; the caller's context sets the
limit. It never logs the messages.

It fails with one of five errors a caller can tell apart:

| Error | When |
|---|---|
| `ErrOffline` | sending the request or reading the answer failed; wraps the cause |
| `ErrNoModel` | status 404 |
| `ErrTimeout` | the context's deadline passed |
| `ErrTooLarge` | the answer is larger than 64 KB |
| `ErrBadAnswer` | a status 200 body that does not decode or has an empty `message.content` |

A cancelled context returns the context's own error. Any other status that is
not 200 returns `llm: server answered <status>`.
