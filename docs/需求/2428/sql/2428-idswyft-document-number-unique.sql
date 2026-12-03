-- 2428 身份服务替换：补齐 idswyft migration 80 的证件号唯一约束
-- 适用：目标库存在 public.identity_profiles（idswyft 档案表），但缺少
--       identity_profiles_document_number_bound / identity_profiles_document_number_unique。
-- 执行前建议备份；脚本可重复执行（约束/索引/迁移记录均做了存在性判断）。
BEGIN;

-- 1) 空字符串指纹归一为 NULL（迁移 80 的 CHECK 只允许 NULL 或 64 位小写 hex）
UPDATE public.identity_profiles
SET document_number_fingerprint = NULL
WHERE document_number_fingerprint = '';

-- 2) 重复数据排查（预期 0 行；若有结果须先人工处置再提交）
SELECT document_number_fingerprint, count(*) AS duplicates
FROM public.identity_profiles
WHERE document_number_fingerprint IS NOT NULL
GROUP BY document_number_fingerprint
HAVING count(*) > 1;

-- 3) 约束：指纹非空时必须是 64 位小写 hex 且已绑定证件
DO $$
BEGIN
  IF NOT EXISTS (
    SELECT 1 FROM pg_constraint
    WHERE conname = 'identity_profiles_document_number_bound'
      AND conrelid = 'public.identity_profiles'::regclass
  ) THEN
    ALTER TABLE public.identity_profiles
      ADD CONSTRAINT identity_profiles_document_number_bound
      CHECK (
        document_number_fingerprint IS NULL OR
        (passport_digest IS NOT NULL AND document_number_fingerprint ~ '^[0-9a-f]{64}$')
      );
  END IF;
END $$;

-- 4) 唯一索引：证件号指纹全局唯一（部分索引，忽略 NULL）
CREATE UNIQUE INDEX IF NOT EXISTS identity_profiles_document_number_unique
  ON public.identity_profiles (document_number_fingerprint)
  WHERE document_number_fingerprint IS NOT NULL;

-- 5) 记录迁移版本，避免 idswyft 迁移器重复执行 80
INSERT INTO public._migrations (name)
VALUES ('80_identity_document_numbers.sql')
ON CONFLICT (name) DO NOTHING;

COMMIT;
