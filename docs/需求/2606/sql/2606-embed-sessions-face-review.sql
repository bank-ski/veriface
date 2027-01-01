-- 需求 2606：人脸会话记录证件认证是否走人工审核，活体通过后据此跳过人证比对并送人工审核。
-- 适配层 AutoMigrate 也会补列；本脚本供关闭自动迁移的环境在部署前幂等执行。
BEGIN;
ALTER TABLE public.embed_sessions
    ADD COLUMN IF NOT EXISTS face_review_required boolean NOT NULL DEFAULT false;
COMMENT ON COLUMN public.embed_sessions.face_review_required IS '证件认证走人工审核：authenticate 活体通过后跳过人像比对直接送审';
COMMIT;
