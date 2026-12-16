-- Optional additive DDL. Startup AutoMigrate adds the column if it is missing.
-- NULL / empty base_url means the official endpoint of internet_environment.
SET @platform_codebuddy_key_base_url_ddl = IF(
 (SELECT COUNT(*) FROM information_schema.tables
  WHERE table_schema=DATABASE() AND table_name='platform_codebuddy_keys') > 0
 AND (SELECT COUNT(*) FROM information_schema.columns
  WHERE table_schema=DATABASE() AND table_name='platform_codebuddy_keys' AND column_name='base_url') = 0,
 'ALTER TABLE platform_codebuddy_keys ADD COLUMN base_url TEXT NULL',
 'SELECT 1');
PREPARE platform_codebuddy_key_base_url_stmt FROM @platform_codebuddy_key_base_url_ddl;
EXECUTE platform_codebuddy_key_base_url_stmt;
DEALLOCATE PREPARE platform_codebuddy_key_base_url_stmt;
