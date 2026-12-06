# Seerr-compatible API

HolyArrs can answer the part of the Seerr and Overseerr API that media servers and their plugins use to send requests. Silo's "Seerr Requests" plugin is one. It is off until the owner turns it on.

## Switch and address

- Switch: put `seerr_api` in the `HOLYARRS_FLAGS` environment variable and restart. Off, every `/seerr/` address answers a bare 404.
- Base URL: your HolyArrs address plus `/seerr`, for example `http://holyarrs:6262/seerr`. Every call lands under `/seerr/api/v1/`.
- Key: an ordinary HolyArrs API key with the admin scope, sent in `X-Api-Key`, made by the owner or an admin. A browser session cannot ask through it. The API lists every person's email and asks in other people's names, so keep the key private.

## Routes

| Route | Answer |
| --- | --- |
| `GET /api/v1/auth/me` | The key's owner: id, email, displayName, permissions 2 |
| `GET /api/v1/user?take=&skip=` | Active people with their alert email, up to 100 a page, with `pageInfo` |
| `POST /api/v1/user` | Always 403. HolyArrs makes no people from another app |
| `GET /api/v1/service/radarr`, `/sonarr` | Server 0 "HolyArrs", and server 1 "HolyArrs 4K" once 4K asks are set up |
| `POST /api/v1/request` | Asks for a movie or show by TMDB id |
| `GET /api/v1/request/{id}`, `GET /api/v1/request` | One request, or a page of them, newest first |
| `GET /api/v1/movie/{tmdbId}`, `/tv/{tmdbId}` | The title's status per tier and its requests |

## Asking

`POST /request` takes `mediaType` (`movie` or `tv`), `mediaId` (TMDB), `is4k`, `seasons` (`"all"` or a list of numbers, tv only), `userId` and `serverId`.

- The ask is made for the person with HolyArrs id `userId`, else for the key's owner. It follows that person's rights: the permission to ask, 4K rights, weekly limits and a Kid's age-rating limit. Someone who may not ask gets 403.
- Match people by setting the same email on their HolyArrs account (`user_ask_settings`, the alert email). People set that email themselves and it is not verified: an address two active people share is left out of the list, and a person who sets someone else's address gets that person's requests made in their own name (with their own limits and rights, never more).
- Only the owner's key can ask in the name of the owner or an admin; an admin's key asks for members and for itself.
- `serverId` must agree with `is4k` (0 plain, 1 4K), else 400.
- A repeat ask answers the existing request with 200. A title already in the Library is 409.

Request status: asked 1, approved 2, turned down 3, available 5. Media status per tier follows that tier's newest ask: asked 2, approved 3, available 5, none or turned down 1.

## Download progress

`downloadStatus` and `downloadStatus4k` list the title's live downloads (size, size left, status, ETA, id). A download counts as 4K when its copy is labelled 4K; otherwise it is plain.

## Limits

No user creation, TMDB ids only, movies and shows only (never music), one server per tier.
