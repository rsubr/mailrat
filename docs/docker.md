# Running mailrat in Docker

`mailrat-web` runs on `gcr.io/distroless/static` as UID/GID 65532, with no shell, no Linux capabilities and a read-only root filesystem. Images build for `linux/amd64` and `linux/arm64`. No image is published; build it yourself.

You need Docker with Compose and BuildKit (buildx). Docker's own packages include both; some distribution packages ship `docker-buildx` separately.

## Behind Traefik (recommended)

`compose.yaml` assumes a Traefik that is already running with the Docker provider, on a shared Docker network. It publishes no host port.

```bash
cp .env.example .env            # set MAILRAT_DOMAIN and your Traefik names
docker network create traefik   # only if Traefik's network does not exist yet
docker compose up -d --build
docker compose exec mailrat /mailrat-web token    # prints the sign-in link
```

| `.env` variable | Meaning | Default |
|---|---|---|
| `MAILRAT_DOMAIN` | Public host name, such as `mail.example.com` | required |
| `TRAEFIK_NETWORK` | Network shared with Traefik | `traefik` |
| `TRAEFIK_ENTRYPOINT` | Traefik's HTTPS entry point | `websecure` |
| `TRAEFIK_CERTRESOLVER` | Traefik's Let's Encrypt resolver | `letsencrypt` |
| `TZ` | Time zone | `UTC` |

If you have no Traefik yet, its static configuration needs at least this (see the [Traefik documentation](https://doc.traefik.io/traefik/)):

```yaml
command:
  - --providers.docker=true
  - --providers.docker.exposedbydefault=false
  - --entrypoints.web.address=:80
  - --entrypoints.web.http.redirections.entrypoint.to=websecure
  - --entrypoints.web.http.redirections.entrypoint.scheme=https
  - --entrypoints.websecure.address=:443
  - --certificatesresolvers.letsencrypt.acme.email=admin@example.com
  - --certificatesresolvers.letsencrypt.acme.storage=/letsencrypt/acme.json
  - --certificatesresolvers.letsencrypt.acme.httpchallenge.entrypoint=web
```

Notes:

- Keep Traefik's default `passHostHeader`. The server accepts only the host in its public URL.
- Live updates use server-sent events, which Traefik streams without extra settings. Do not add the `buffering` middleware to this router.
- Containers on the shared network can reach port 9000 directly, without TLS. They still need the access token. Use a network that only Traefik and mailrat join if that matters.
- The access token is the only sign-in. For a server on the public internet, consider an extra Traefik middleware (IP allow list or forward auth).

## Without Traefik

For a local try-out, publish on loopback only, keeping the same port on both sides:

```bash
docker build -t mailrat-web .
docker run -d --name mailrat \
  --read-only --cap-drop ALL --security-opt no-new-privileges \
  --pids-limit 200 --memory 1g --tmpfs /tmp:size=128m,noexec,nosuid,nodev \
  -v mailrat-data:/data -p 127.0.0.1:9000:9000 mailrat-web
docker exec mailrat /mailrat-web token
```

Never publish the port on a public address: it is plain HTTP.

## Access token

The container does not log the token. `/mailrat-web token` prints the sign-in link. To replace the token and sign out every browser:

```bash
docker compose exec mailrat /mailrat-web token --reset-token
docker compose restart mailrat
```

## Google sign-in

Follow [Google setup](../README.md#google-setup), including publishing the consent screen to "In production", then choose **Add Account…** and upload `credentials.json` in the browser; it is stored in the data volume. After you approve in Google, the browser is sent to a `http://127.0.0.1:...` page that fails to load. Copy that whole address and paste it into the dialog.

## Settings

| Environment variable | Flag | In the image |
|---|---|---|
| `MAILRAT_ADDR` | `--addr` | `0.0.0.0:9000` |
| `MAILRAT_LISTEN_ANY=1` | `--listen-any` | on: permits `0.0.0.0` |
| `MAILRAT_PUBLIC_URL` | `--public-url` | set by `compose.yaml`; adds the allowed host and origin, and makes the cookie Secure for `https` |
| `MAILRAT_HIDE_LINK=1` | `--hide-link` | on |
| `MAILRAT_DATA_DIR` | `--data-dir` | `/data` |

## Data, backup and upgrade

Everything is in the `mailrat_data` volume, including mail and Google tokens, unencrypted. Back it up with the server stopped:

```bash
docker compose stop mailrat
docker compose cp mailrat:/data ../mailrat-backup
docker compose start mailrat
```

Upgrade with `git pull && docker compose up -d --build`. A bind mount in place of the volume must be owned by `65532:65532`.

To move an existing `~/.mailrat`, stop both servers, then:

```bash
docker compose create
docker compose cp ~/.mailrat/. mailrat:/data     # then fix the owner:
docker run --rm -v mailrat_data:/data alpine chown -R 65532:65532 /data
docker compose start
```

## Images and the network

The server refuses to fetch mail images from private, loopback, link-local and its own addresses, which covers other containers, the Docker host's bridge address and cloud metadata. Inside a container it cannot know the host's **public** IP, so an image address in a mail can make it send a GET to ports 80 or 443 there (only an image response is kept). If services on that address trust requests from the host itself, block that route with a firewall rule.

## Multi-arch build

The build cross-compiles, so no emulation is needed:

```bash
docker buildx create --name multiarch --use     # once
docker buildx build --platform linux/amd64,linux/arm64 -t mailrat-web --output type=oci,dest=mailrat-web.tar .
```

Set `--build-arg VERSION=…`, `REVISION=…` and `CREATED=…` to fill the OCI labels. The base images are pinned by digest in the `Dockerfile`; update them there to get security fixes.
