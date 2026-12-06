---
title: Download progress on asks
description: Read how far the download of an ask has come, from the asks routes.
level: Expert
---

A request app that sits in front of HolyArrs can show how far the download of an ask has come. It uses the ordinary asks routes and an ordinary API key.

`GET /api/v1/asks/{id}` and `GET /api/v1/asks` add `download` to an approved ask that has a download on its way, for the tier the ask is for (4K or standard) and for its own seasons or albums:

| Field | Meaning |
|---|---|
| `phase` | `downloading`, `stalled`, `paused`, `queued` or `importing` (the download is done and waits to be imported) |
| `downloads` | How many downloads |
| `size_bytes`, `left_bytes`, `done_bytes`, `percent` | Size and how far. Size is 0 when the release size is unknown |
| `eta_seconds` | Time left of the busiest download; left out when not known |

`download` is left out when nothing is on its way. A title in the Library has `state` `available`. It is shown only to people who approve, and to keys of owners and admins; the people who asked see the `step` only, with no percent and no download names.
