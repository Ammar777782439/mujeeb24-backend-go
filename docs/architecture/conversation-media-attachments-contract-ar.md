# Conversation Media & Attachments — Contract and Implementation Status

**Branch:** `feat/conversation-media-attachments`  
**Status:** Tenant-safe persistence, generic bounded merchant attachment upload, WhatsApp inbound ingestion for supported media kinds, scoped private reads, and generic single-attachment outbound persistence/resolution are implemented in the feature branch. Live provider/storage verification and frontend UX remain separate gates.

## 1. Current repository facts

- `migrations/000083_catalog_media_mvp` introduced `media_assets` for Catalog images and `catalog_media_links` for CatalogItem/Variant galleries.
- `migrations/000084_catalog_media_backblaze` added Backblaze as a supported storage provider for the existing media objects.
- `CatalogMediaRepository` remains the owner of Catalog gallery rules. It still creates assets with `purpose='catalog'`.
- `communication_messages` is the Mujeeb-owned communication record and has a composite unique key `(business_id, id)`.
- The existing SocialAPI adapter can send a single image URL in its outbound message request, but that is not a generic multi-format media contract.

## 2. Separation rule

Shared media bytes and metadata do not imply shared domain relationships.

```text
CatalogItem / Variant
  -> catalog_media_links
  -> MediaAsset(purpose=catalog)

CommunicationMessage
  -> message_attachments
  -> MediaAsset(purpose=conversation_attachment)

Business brand media
  -> future business-owned relation
  -> MediaAsset(purpose=business_brand, reserved only)
```

`catalog_media_links` must never be used for message attachments. CatalogItem, Variant and Offer contracts remain unchanged. The `business_brand` purpose is reserved by the current schema but no brand relation or brand upload use case is implemented by this PR.

## 3. Implemented in the current branch

- Provider-neutral `AttachmentKind` values: `image`, `video`, `audio`, `document`, `file`.
- Inbound references are provider-neutral opaque references with MIME/name/size values treated as untrusted hints.
- Outbound references identify a Mujeeb-owned `MediaAssetID`; they contain no storage URL, bucket key, or provider media ID.
- Migration `000087_conversation_media_attachments` adds `media_kind`, adds the `pending_ingestion` asset status, permits the `conversation_attachment` purpose, and creates `message_attachments`.
- The private S3 transport accepts only `catalog/` and `conversation/` key namespaces. Catalog behavior remains controlled by `CATALOG_MEDIA_ENABLED`; conversation object-store initialization has its own `CONVERSATION_MEDIA_ENABLED` flag.
- `message_attachments` references both `communication_messages` and `media_assets` through composite `(business_id, id)` foreign keys.
- `ConversationMediaIngestionRepository` creates pending conversation assets for supported logical kinds and promotes server-verified metadata for supported images, video, audio, documents and files.
- SocialAPI webhook normalization reads `content.media[]`, validates that its URLs are HTTPS, discards those URLs, and emits opaque references based on the stable SocialAPI interaction ID and attachment position.
- `InboundMediaSourceResolver` resolves that opaque ID through SocialAPI's authenticated conversation message-history endpoint and returns the current `attachment_url` only for immediate ingestion use; the URL is not stored.
- `ProviderInboundStore.Materialize` creates pending MediaAsset and MessageAttachment records atomically with the communication message. The provider reference is not a URL.
- `MessageAttachmentRepository` creates and lists tenant-scoped links. A relation can become `ready` only if its underlying conversation MediaAsset is already `ready` and has the same kind.
- `POST /api/v1/businesses/{business_id}/conversation-media/uploads` accepts a bounded base64 attachment (25 MiB decoded), verifies the actual bytes and MIME server-side, checks image dimensions, writes to the recorded private-storage provider, and returns a `ready` `MediaAsset(purpose=conversation_attachment)`. `ManualOutboundMessageService` can link one ready asset of any supported kind to a public message through `attachment_media_ids`.
- Conversation message projections list attachment IDs, media IDs, kind, caption and state without exposing storage keys or SocialAPI references. The conversation/message-scoped read URL endpoint checks tenant, conversation, public message, attachment and ready asset before returning a five-minute signed URL.
- Provider source references are opaque IDs only; HTTP(S) URLs are rejected by the repository and database constraint. The reference is cleared after successful ingestion.
- The repositories perform local SQL only. Their methods can join a caller-owned `TransactionManager` transaction via the transaction context.

## 4. Current implementation limit

Merchant upload, inbound WhatsApp materialization and outbound dispatch now support the provider-neutral kinds `image`, `video`, `audio`, `document`, and `file`, subject to a server-side MIME allowlist and a 25 MiB decoded upload/download bound. Images are verified as JPEG/PNG and decoded for dimension/pixel limits. Video/audio/document/archive formats are verified by byte signatures and an explicit MIME allowlist; unsupported or ambiguous formats are rejected.

The current SocialAPI history contract exposes one `attachment_url` per message, so this implementation handles the first attachment position only and sends at most one attachment per outbound message. Inbound ingestion is enabled only for WhatsApp through SocialAPI's authenticated media proxy. Instagram remains image-only for outbound. Facebook/Messenger generic outbound is accepted by the adapter, but this change does not claim live provider verification. The 25 MiB limit is Mujeeb's application bound, not a claim about WhatsApp's maximum.

## 5. Inbound flow — WhatsApp supported media kinds

```text
SocialAPI webhook
  -> signature verification + event ledger/idempotency
  -> normalize content.media[] to opaque SocialAPI interaction-id/index references
  -> persist message + pending MediaAsset + MessageAttachment in one local transaction
  -> source resolver looks up the stable interaction ID in SocialAPI message history
  -> lease-based claim (WhatsApp, first attachment position)
  -> authenticated SocialAPI media lookup and bounded download outside SQL
  -> MIME/signature, size, image dimensions when applicable, and SHA-256 verification
  -> private Object Storage write to the MediaAsset's recorded provider
  -> mark MediaAsset and MessageAttachment ready through local SQL
  -> message list exposes state; authorized read URL is available when ready
```

Do not block webhook acknowledgement on a media download. If ingestion fails, preserve the text message and mark the attachment unavailable/failed.

## 6. Outbound flow — one generic attachment

```text
Merchant upload request
  -> POST /businesses/{business_id}/conversation-media/uploads (base64 bytes + optional kind/name hint)
  -> bounded decode + server-side byte/MIME verification
  -> private Object Storage
  -> MediaAsset ready
  -> manual outbound command references one attachment_media_id
  -> tenant + purpose + readiness + channel-kind + feature flag + capability validation
  -> OutboundMessage + CommunicationMessage + MessageAttachment + Outbox in one local transaction
  -> outbox worker resolves the relation and recorded storage provider outside SQL transaction
  -> short-lived HTTPS URL is created at dispatch
  -> SocialAPI attachment_url send
```

Never persist public or presigned URLs as canonical references. Generate a short-lived read URL only at the authorized delivery boundary. An unknown provider outcome follows the existing dead-letter/reconciliation rule; never blind-retry.

## 7. Explicitly not implemented

- Multiple attachments in one provider message; SocialAPI history currently exposes one attachment URL and send remains one attachment per message.
- Multipart/upload-intent/finalize; the bounded JSON Base64 endpoint remains the upload contract.
- Live SocialAPI delivery confirmation for each WhatsApp kind and production object-storage read/write verification.
- Provider-side malware scanning, thumbnails/transcoding, retention, orphan cleanup and media quota accounting.
- Original filename persistence; filename is currently an upload-time format hint and is not stored as canonical asset metadata.
- Business logo/cover relation and brand-asset management.

## 8. Next implementation gates

1. Run CI and targeted unit/PostgreSQL integration tests for image, video, audio, PDF/Office document and archive cases.
2. Verify live WhatsApp sends and inbound retrieval for each enabled MIME kind against the connected SocialAPI account.
3. Verify private object-storage writes, signed reads, expiry and provider pinning.
4. Add tenant-scoped realtime attachment-state notifications when inbound ingestion completes or fails.
5. Add more attachment positions or additional channels only after their provider retrieval/send contracts are evidenced.
6. Define malware scanning, orphan cleanup, storage quotas, retention and backup/restore proof.

## 9. Provider contract references

- Repository evidence: [`docs/integration/socialapi-official-research.md`](../integration/socialapi-official-research.md).
- Upstream message history: [List messages in a conversation](https://docs.social-api.ai/api-reference/inbox/list-messages-in-a-conversation).
- Upstream inbox behavior: [Unified inbox](https://docs.social-api.ai/guides/inbox).

SocialAPI interaction IDs are treated as opaque strings. The adapter encodes and decodes the whole ID for an internal reference; it does not parse prefixes or embedded platform identifiers.

This is a persistence and source-resolution foundation, not end-to-end support for customer media.