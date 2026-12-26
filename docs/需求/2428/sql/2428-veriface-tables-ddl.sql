-- veriface udpay 适配层数据表完整 DDL（public schema）
-- 来源：从本地开发库以 pg_dump --schema-only 导出并整理，包含 2428 约束与生命周期围栏触发器。
-- 用途：空库初始化与结构对照；已有库升级走同目录迁移脚本与 udpay AutoMigrate（UDPAY_MIGRATE_ONLY=1）。
-- 7 张表：前 5 张由 udpay AutoMigrate 维护，后 2 张档案表由 2428 配套 SQL 维护。

BEGIN;

-- ---------------------------------------------------------------------------
-- udpay AutoMigrate 表
-- ---------------------------------------------------------------------------

CREATE TABLE public.identity_operations (
    id uuid NOT NULL,
    tenant_id uuid NOT NULL,
    operation_id uuid NOT NULL,
    user_id character varying(256) NOT NULL,
    profile_id uuid NOT NULL,
    response_snapshot_enc text NOT NULL,
    created_at timestamp with time zone NOT NULL,
    CONSTRAINT identity_operations_pkey PRIMARY KEY (id)
);

CREATE UNIQUE INDEX ux_udpay_operations_tenant_op
    ON public.identity_operations USING btree (tenant_id, operation_id);

CREATE TABLE public.embed_sessions (
    id uuid NOT NULL,
    tenant_id uuid NOT NULL,
    profile_id uuid NOT NULL,
    user_id character varying(256) NOT NULL,
    mode character varying(32) DEFAULT 'authenticate'::character varying NOT NULL,
    token_hash character varying(128) NOT NULL,
    parent_origin character varying(256) NOT NULL,
    callback_host character varying(256),
    profile_revision bigint NOT NULL,
    profile_revision_uuid character varying(36) DEFAULT ''::character varying NOT NULL,
    status character varying(32) DEFAULT 'active'::character varying NOT NULL,
    result_json text,
    mismatch_photos_enc text,
    challenge_id character varying(64) DEFAULT ''::character varying NOT NULL,
    challenge_actions text,
    challenge_frames_per_action integer DEFAULT 0 NOT NULL,
    challenge_frame_count integer DEFAULT 0 NOT NULL,
    challenge_nonce character varying(64) DEFAULT ''::character varying NOT NULL,
    challenge_expires_at timestamp with time zone,
    challenge_consumed_at timestamp with time zone,
    expires_at timestamp with time zone NOT NULL,
    created_at timestamp with time zone NOT NULL,
    CONSTRAINT embed_sessions_pkey PRIMARY KEY (id)
);

CREATE UNIQUE INDEX ux_udpay_sessions_token
    ON public.embed_sessions USING btree (token_hash);

CREATE INDEX ix_udpay_sessions_tenant_user
    ON public.embed_sessions USING btree (tenant_id, user_id);

CREATE TABLE public.identity_history (
    seq_id bigint NOT NULL,
    record_id uuid NOT NULL,
    tenant_id uuid NOT NULL,
    user_id character varying(256) NOT NULL,
    operation character varying(32) NOT NULL,
    document_type character varying(32),
    status character varying(32) DEFAULT 'passed'::character varying NOT NULL,
    failure_code character varying(64),
    liveness_score double precision,
    face_distance double precision,
    photo_count integer DEFAULT 0 NOT NULL,
    photos_enc text,
    created_at timestamp with time zone NOT NULL,
    completed_at timestamp with time zone,
    CONSTRAINT identity_history_pkey PRIMARY KEY (seq_id)
);

CREATE SEQUENCE public.identity_history_seq_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;

ALTER SEQUENCE public.identity_history_seq_id_seq OWNED BY public.identity_history.seq_id;

ALTER TABLE ONLY public.identity_history
    ALTER COLUMN seq_id SET DEFAULT nextval('public.identity_history_seq_id_seq'::regclass);

CREATE UNIQUE INDEX ux_udpay_history_record
    ON public.identity_history USING btree (record_id);

CREATE INDEX ix_udpay_history_tenant_user_seq
    ON public.identity_history USING btree (tenant_id, user_id);

CREATE TABLE public.callback_events (
    event_id uuid NOT NULL,
    embed_session_id uuid NOT NULL,
    tenant_id uuid NOT NULL,
    event_type character varying(32) NOT NULL,
    target_url character varying(512) NOT NULL,
    status character varying(32) DEFAULT 'pending'::character varying NOT NULL,
    attempts integer DEFAULT 0 NOT NULL,
    last_http_status integer,
    failure_code character varying(64),
    lease_expires_at timestamp with time zone,
    created_at timestamp with time zone NOT NULL,
    completed_at timestamp with time zone,
    CONSTRAINT callback_events_pkey PRIMARY KEY (event_id)
);

CREATE INDEX ix_udpay_callbacks_session_created
    ON public.callback_events USING btree (created_at, embed_session_id);

CREATE TABLE public.identity_verifications (
    id uuid NOT NULL,
    tenant_id uuid NOT NULL,
    user_id character varying(256) NOT NULL,
    document_type character varying(32) NOT NULL,
    front_digest character varying(64) NOT NULL,
    back_digest character varying(64) NOT NULL,
    fields_ciphertext text NOT NULL,
    expires_at timestamp with time zone NOT NULL,
    created_at timestamp with time zone NOT NULL,
    CONSTRAINT identity_verifications_pkey PRIMARY KEY (id)
);

CREATE INDEX ix_udpay_verifications_tenant_user
    ON public.identity_verifications USING btree (tenant_id, user_id);

CREATE INDEX ix_udpay_verifications_expires
    ON public.identity_verifications USING btree (expires_at);

-- ---------------------------------------------------------------------------
-- 直连档案表（2428 配套 SQL 维护）
-- 新档案在独立列 face_portrait_base64 保存证件人脸照片（简单 base64），在独立列
-- face_embedding 保存人脸向量（明文 JSON 数组）；passport_ciphertext、passport_fields_ciphertext、
-- document_back_ciphertext、certified_face_ciphertext、certified_snapshots_ciphertext
-- 仅旧档案保留，新档案写入 NULL。
-- ---------------------------------------------------------------------------

CREATE TABLE public.identity_profiles (
    id uuid NOT NULL,
    developer_id uuid NOT NULL,
    external_user_id text NOT NULL,
    passport_digest text,
    passport_ciphertext text,
    passport_fields_ciphertext text,
    face_portrait_base64 text,
    face_embedding text,
    certified_face_ciphertext text,
    certified_snapshots_ciphertext text,
    authenticated_at timestamp with time zone,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    document_type text DEFAULT 'passport'::text,
    document_back_ciphertext text,
    lifecycle_revision uuid DEFAULT '00000000-0000-0000-0000-000000000000'::uuid NOT NULL,
    document_number_fingerprint text,
    CONSTRAINT identity_profiles_pkey PRIMARY KEY (id),
    CONSTRAINT identity_profiles_developer_id_external_user_id_key UNIQUE (developer_id, external_user_id),
    CONSTRAINT identity_profiles_check CHECK (((certified_face_ciphertext IS NULL) OR (authenticated_at IS NOT NULL))),
    CONSTRAINT identity_profiles_document_binding_check CHECK ((((passport_digest IS NULL) AND (passport_ciphertext IS NULL) AND (passport_fields_ciphertext IS NULL) AND (document_type IS NULL) AND (document_back_ciphertext IS NULL) AND (face_portrait_base64 IS NULL)) OR ((passport_digest IS NOT NULL) AND (document_type IS NOT NULL) AND ((passport_ciphertext IS NOT NULL) OR (face_portrait_base64 IS NOT NULL)) AND ((passport_fields_ciphertext IS NOT NULL) OR (face_embedding IS NOT NULL))))),
    CONSTRAINT identity_profiles_document_number_bound CHECK (((document_number_fingerprint IS NULL) OR ((passport_digest IS NOT NULL) AND (document_number_fingerprint ~ '^[0-9a-f]{64}$'::text)))),
    CONSTRAINT identity_profiles_document_type_check CHECK ((document_type = ANY (ARRAY['passport'::text, 'br_cin'::text, 'br_rg'::text, 'national_id'::text, 'cn_resident_id'::text, 'br_cnh'::text]))),
    CONSTRAINT identity_profiles_external_user_id_check CHECK (((length(external_user_id) >= 1) AND (length(external_user_id) <= 256))),
    CONSTRAINT identity_profiles_snapshots_require_face CHECK (((certified_snapshots_ciphertext IS NULL) OR (certified_face_ciphertext IS NOT NULL)))
);

CREATE UNIQUE INDEX identity_profiles_current_revision
    ON public.identity_profiles USING btree (id, lifecycle_revision);

CREATE UNIQUE INDEX identity_profiles_document_number_unique
    ON public.identity_profiles USING btree (document_number_fingerprint)
    WHERE (document_number_fingerprint IS NOT NULL);

CREATE TABLE public.identity_profile_tombstones (
    id uuid NOT NULL,
    CONSTRAINT identity_profile_tombstones_pkey PRIMARY KEY (id)
);

CREATE OR REPLACE FUNCTION public.fence_identity_profile_lifecycle()
RETURNS trigger
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path TO 'public', 'pg_temp'
AS $function$
DECLARE profile_uuid uuid;
BEGIN
  IF TG_OP = 'DELETE' THEN
    profile_uuid := OLD.id;
  ELSE
    profile_uuid := NEW.id;
  END IF;
  PERFORM pg_advisory_xact_lock(hashtextextended(profile_uuid::text, 663049));
  IF TG_OP = 'DELETE' THEN
    INSERT INTO identity_profile_tombstones (id) VALUES (profile_uuid) ON CONFLICT DO NOTHING;
    RETURN OLD;
  END IF;
  IF EXISTS (SELECT 1 FROM identity_profile_tombstones WHERE id = profile_uuid) THEN
    RAISE EXCEPTION 'Identity creation already erased' USING ERRCODE = '23505';
  END IF;
  RETURN NEW;
END;
$function$;

CREATE TRIGGER identity_profile_lifecycle_fence
    BEFORE INSERT OR DELETE ON public.identity_profiles
    FOR EACH ROW EXECUTE FUNCTION public.fence_identity_profile_lifecycle();

COMMIT;
