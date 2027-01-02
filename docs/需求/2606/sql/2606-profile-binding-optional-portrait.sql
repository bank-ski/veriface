-- 需求 2606：人工审核补建档允许只绑定证件且暂无人像/向量，放宽 identity_profiles 证件绑定约束。
-- 原约束要求绑定证件时人脸照片或旧证件密文、人脸向量或旧字段密文至少各有一个非空；
-- 补建档流程人像门禁未通过时按无人像兜底先绑定证件，后续人脸认证人工审核通过再写人脸向量。
-- 幂等可重复执行。
BEGIN;
ALTER TABLE public.identity_profiles DROP CONSTRAINT IF EXISTS identity_profiles_document_binding_check;
ALTER TABLE public.identity_profiles ADD CONSTRAINT identity_profiles_document_binding_check CHECK (
  (passport_digest IS NULL AND passport_ciphertext IS NULL AND passport_fields_ciphertext IS NULL
    AND document_type IS NULL AND document_back_ciphertext IS NULL AND face_portrait_base64 IS NULL)
  OR (passport_digest IS NOT NULL AND document_type IS NOT NULL)
);
COMMIT;
