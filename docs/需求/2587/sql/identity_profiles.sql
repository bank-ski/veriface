-- 2428 veriface 档案仅保存证件人脸照片与人脸向量：
-- 新档案不再保存证件字段 JSON、证件背面完整照片、认证自拍与三相抓拍，需放宽对应约束。
-- 列约定：face_portrait_base64 单独保存证件提取的人脸照片（简单 base64），
-- face_embedding 单独保存人脸向量（明文 JSON 数组）；
-- passport_ciphertext、passport_fields_ciphertext 仅旧档案保留。
-- 幂等：可重复执行。

BEGIN;

LOCK TABLE public.identity_profiles IN ACCESS EXCLUSIVE MODE;

ALTER TABLE public.identity_profiles
  ADD COLUMN IF NOT EXISTS face_portrait_base64 text;
ALTER TABLE public.identity_profiles
  ADD COLUMN IF NOT EXISTS face_embedding text;

-- 新档案不再写入 document_back_ciphertext，背面约束改为可空。
ALTER TABLE public.identity_profiles
  DROP CONSTRAINT IF EXISTS identity_profiles_document_back_check;

-- 绑定分支允许新档案（face_portrait_base64 + face_embedding）与旧档案
-- （passport_ciphertext + passport_fields_ciphertext）两种形态。
ALTER TABLE public.identity_profiles
  DROP CONSTRAINT IF EXISTS identity_profiles_document_binding_check;
ALTER TABLE public.identity_profiles
  DROP COLUMN IF EXISTS face_embedding_ciphertext;
ALTER TABLE public.identity_profiles
  ADD CONSTRAINT identity_profiles_document_binding_check CHECK (
    (passport_digest IS NULL AND passport_ciphertext IS NULL AND passport_fields_ciphertext IS NULL
      AND document_type IS NULL AND document_back_ciphertext IS NULL AND face_portrait_base64 IS NULL)
    OR (passport_digest IS NOT NULL AND document_type IS NOT NULL
      AND (passport_ciphertext IS NOT NULL OR face_portrait_base64 IS NOT NULL)
      AND (passport_fields_ciphertext IS NOT NULL OR face_embedding IS NOT NULL))
  );

-- 新档案只记录 authenticated_at，不再保存认证照；保留旧档案认证照与认证时间成对约束。
ALTER TABLE public.identity_profiles
  DROP CONSTRAINT IF EXISTS identity_profiles_check;
ALTER TABLE public.identity_profiles
  ADD CONSTRAINT identity_profiles_check
  CHECK (certified_face_ciphertext IS NULL OR authenticated_at IS NOT NULL);

COMMIT;
