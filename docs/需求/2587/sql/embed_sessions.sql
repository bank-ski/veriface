-- 2587 人脸活体服务端多步动作挑战：embed_sessions 保存挑战动作序列与一次性消费状态。
-- 幂等：可重复执行。

BEGIN;

ALTER TABLE public.embed_sessions
  ADD COLUMN IF NOT EXISTS challenge_id character varying(64) DEFAULT ''::character varying NOT NULL;
ALTER TABLE public.embed_sessions
  ADD COLUMN IF NOT EXISTS challenge_actions text;
ALTER TABLE public.embed_sessions
  ADD COLUMN IF NOT EXISTS challenge_frames_per_action integer DEFAULT 0 NOT NULL;
ALTER TABLE public.embed_sessions
  ADD COLUMN IF NOT EXISTS challenge_frame_count integer DEFAULT 0 NOT NULL;
ALTER TABLE public.embed_sessions
  ADD COLUMN IF NOT EXISTS challenge_nonce character varying(64) DEFAULT ''::character varying NOT NULL;
ALTER TABLE public.embed_sessions
  ADD COLUMN IF NOT EXISTS challenge_expires_at timestamp with time zone;
ALTER TABLE public.embed_sessions
  ADD COLUMN IF NOT EXISTS challenge_consumed_at timestamp with time zone;

COMMIT;
