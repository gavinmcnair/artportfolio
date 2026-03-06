# artportfolio

A self-hosted portfolio CMS for artists. Go backend with SQLite — no external database needed.

## Features

- Public gallery with category filtering, masonry layout, and lightbox
- Admin panel for managing site content, categories, and images
- Automatic thumbnail generation
- Single binary with embedded SQLite
- Docker support with persistent volume

## Quick Start

```bash
go run .
```

Open `http://localhost:8080` for the public site and `http://localhost:8080/admin` for the admin panel.

Default password: `changeme`

## Environment Variables

| Variable | Default | Purpose |
|----------|---------|---------|
| `PORT` | `8080` | Listen port |
| `DATA_DIR` | `./data` | Persistent storage (DB + uploads) |
| `SESSION_SECRET` | *(auto-generated)* | Cookie signing key |

The default admin password is `changeme`. Change it via the admin panel after first login.

## Docker

```bash
docker build -t artportfolio .
docker run -p 8080:8080 -v $(pwd)/data:/app/data artportfolio
```

## Usage

1. Go to `/admin` and log in
2. Create categories (e.g. "Paintings", "Photography")
3. Upload images to each category
4. Edit the site title, about text, and contact details
5. Visit the public site to see your portfolio

## Development

```bash
go mod tidy
go run .
```

Requires Go 1.23+ and CGO (for SQLite).

## License

MIT
