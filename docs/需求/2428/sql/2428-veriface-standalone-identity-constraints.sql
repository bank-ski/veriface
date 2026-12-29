-- 2428 veriface 独立档案库：将 public.identity_profiles 调整为 veriface 期望约束
-- 适用：已有存量档案；仅移除 developers 外键，不删除 developers 表。
-- 执行前：停止 veriface 与 cpay KYC 写入并备份数据库；本脚本在事务内执行，任一校验失败整体回滚。
-- 幂等：可重复执行；检查约束采用 DROP ... IF EXISTS 后重建，唯一约束/索引做存在性判断。

BEGIN;

-- 约束重建期间拒绝并发写入，避免校验与写入交错。
LOCK TABLE public.identity_profiles IN ACCESS EXCLUSIVE MODE;

-- 1. 移除 developers 外键；developer_id 仍作为加密作用域的固定租户。
ALTER TABLE public.identity_profiles
  DROP CONSTRAINT IF EXISTS identity_profiles_developer_id_fkey;

-- 2. 补齐列与可空性（对齐 idswyft 迁移 65–80 的最终结构）。
ALTER TABLE public.identity_profiles ADD COLUMN IF NOT EXISTS document_type text DEFAULT 'passport';
ALTER TABLE public.identity_profiles ADD COLUMN IF NOT EXISTS document_back_ciphertext text;
ALTER TABLE public.identity_profiles ADD COLUMN IF NOT EXISTS certified_snapshots_ciphertext text;
ALTER TABLE public.identity_profiles ADD COLUMN IF NOT EXISTS lifecycle_revision uuid DEFAULT '00000000-0000-0000-0000-000000000000';
ALTER TABLE public.identity_profiles ADD COLUMN IF NOT EXISTS document_number_fingerprint text;
ALTER TABLE public.identity_profiles ADD COLUMN IF NOT EXISTS face_portrait_base64 text;
ALTER TABLE public.identity_profiles ADD COLUMN IF NOT EXISTS face_embedding text;

ALTER TABLE public.identity_profiles ALTER COLUMN passport_digest DROP NOT NULL;
ALTER TABLE public.identity_profiles ALTER COLUMN passport_ciphertext DROP NOT NULL;
ALTER TABLE public.identity_profiles ALTER COLUMN passport_fields_ciphertext DROP NOT NULL;
ALTER TABLE public.identity_profiles ALTER COLUMN document_type DROP NOT NULL;

UPDATE public.identity_profiles
  SET lifecycle_revision = '00000000-0000-0000-0000-000000000000'
  WHERE lifecycle_revision IS NULL;
ALTER TABLE public.identity_profiles ALTER COLUMN lifecycle_revision SET DEFAULT '00000000-0000-0000-0000-000000000000';
ALTER TABLE public.identity_profiles ALTER COLUMN lifecycle_revision SET NOT NULL;

-- 空字符串指纹归一为 NULL；CHECK 只允许 NULL 或 64 位小写 hex。
UPDATE public.identity_profiles
  SET document_number_fingerprint = NULL
  WHERE document_number_fingerprint = '';
ALTER TABLE public.identity_profiles ALTER COLUMN document_number_fingerprint DROP DEFAULT;

-- 重复指纹必须先人工处理，避免后续部分唯一索引失败。
DO $$
BEGIN
  IF EXISTS (
    SELECT 1 FROM public.identity_profiles
    WHERE document_number_fingerprint IS NOT NULL
    GROUP BY document_number_fingerprint
    HAVING count(*) > 1
  ) THEN
    RAISE EXCEPTION 'identity_profiles 存在重复 document_number_fingerprint，请先人工处理';
  END IF;
END $$;

-- 3. 统一到最终 CHECK 定义（重建会校验存量数据，失败则整体回滚）。
ALTER TABLE public.identity_profiles DROP CONSTRAINT IF EXISTS identity_profiles_document_type_check;
ALTER TABLE public.identity_profiles ADD CONSTRAINT identity_profiles_document_type_check
  CHECK (document_type = ANY (ARRAY['passport', 'br_cin', 'br_rg', 'national_id', 'cn_resident_id', 'br_cnh']));

-- 新档案只保存证件提取的人脸照片（face_portrait_base64）与人脸向量（face_embedding），
-- 不再保存证件字段 JSON、证件背面、认证自拍与三相抓拍完整照片；相关旧列仅旧档案保留。
ALTER TABLE public.identity_profiles DROP CONSTRAINT IF EXISTS identity_profiles_document_back_check;

ALTER TABLE public.identity_profiles DROP CONSTRAINT IF EXISTS identity_profiles_document_binding_check;
ALTER TABLE public.identity_profiles ADD CONSTRAINT identity_profiles_document_binding_check CHECK (
  (passport_digest IS NULL AND passport_ciphertext IS NULL AND passport_fields_ciphertext IS NULL
    AND document_type IS NULL AND document_back_ciphertext IS NULL AND face_portrait_base64 IS NULL)
  OR (passport_digest IS NOT NULL AND document_type IS NOT NULL
    AND (passport_ciphertext IS NOT NULL OR face_portrait_base64 IS NOT NULL)
    AND (passport_fields_ciphertext IS NOT NULL OR face_embedding IS NOT NULL))
);

ALTER TABLE public.identity_profiles DROP CONSTRAINT IF EXISTS identity_profiles_document_number_bound;
ALTER TABLE public.identity_profiles ADD CONSTRAINT identity_profiles_document_number_bound CHECK (
  document_number_fingerprint IS NULL
  OR (passport_digest IS NOT NULL AND document_number_fingerprint ~ '^[0-9a-f]{64}$')
);

ALTER TABLE public.identity_profiles DROP CONSTRAINT IF EXISTS identity_profiles_snapshots_require_face;
ALTER TABLE public.identity_profiles ADD CONSTRAINT identity_profiles_snapshots_require_face CHECK (
  certified_snapshots_ciphertext IS NULL OR certified_face_ciphertext IS NOT NULL
);

ALTER TABLE public.identity_profiles DROP CONSTRAINT IF EXISTS identity_profiles_check;
ALTER TABLE public.identity_profiles ADD CONSTRAINT identity_profiles_check
  CHECK (certified_face_ciphertext IS NULL OR authenticated_at IS NOT NULL);

ALTER TABLE public.identity_profiles DROP CONSTRAINT IF EXISTS identity_profiles_external_user_id_check;
ALTER TABLE public.identity_profiles ADD CONSTRAINT identity_profiles_external_user_id_check
  CHECK (length(external_user_id) BETWEEN 1 AND 256);

-- 唯一约束（开发者 + 外部用户）缺失时补建，不重复添加。
DO $$
BEGIN
  IF NOT EXISTS (
    SELECT 1 FROM pg_constraint
    WHERE conrelid = 'public.identity_profiles'::regclass
      AND conname = 'identity_profiles_developer_id_external_user_id_key'
  ) THEN
    ALTER TABLE public.identity_profiles
      ADD CONSTRAINT identity_profiles_developer_id_external_user_id_key UNIQUE (developer_id, external_user_id);
  END IF;
END $$;

-- 4. 索引：证件号指纹全局唯一（忽略 NULL）；生命周期版本用于历史外键。
CREATE UNIQUE INDEX IF NOT EXISTS identity_profiles_document_number_unique
  ON public.identity_profiles (document_number_fingerprint)
  WHERE document_number_fingerprint IS NOT NULL;
CREATE UNIQUE INDEX IF NOT EXISTS identity_profiles_current_revision
  ON public.identity_profiles (id, lifecycle_revision);

-- 5. 删除围栏：墓碑表 + 触发器（触发器只保留随机档案 UUID，不关联用户/证件）。
CREATE TABLE IF NOT EXISTS public.identity_profile_tombstones (
  id uuid PRIMARY KEY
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

REVOKE ALL ON FUNCTION public.fence_identity_profile_lifecycle() FROM PUBLIC;
DROP TRIGGER IF EXISTS identity_profile_lifecycle_fence ON public.identity_profiles;
CREATE TRIGGER identity_profile_lifecycle_fence
  BEFORE INSERT OR DELETE ON public.identity_profiles
  FOR EACH ROW EXECUTE FUNCTION public.fence_identity_profile_lifecycle();

-- 6. 可选：如果该库只归 veriface 使用且应用账号不是表 owner，按需禁用旧 RLS 策略。
-- ALTER TABLE public.identity_profiles DISABLE ROW LEVEL SECURITY;
-- DROP POLICY IF EXISTS identity_profiles_service ON public.identity_profiles;

-- 注意：api_keys.developer_id 外键不在本脚本范围；static-only 部署可另行移走 api_keys。
-- 注意：developers 表暂不删除；确认无其他表引用后再另行处理。

COMMIT;
