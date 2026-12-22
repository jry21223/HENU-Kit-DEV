-- Published display names belong to the bank. Never mutate sealed source versions.
CREATE OR REPLACE FUNCTION quizcraft_subject_name(code text, fallback text)
RETURNS text LANGUAGE sql IMMUTABLE AS $$
    SELECT CASE code
        WHEN 'computer_fundamentals' THEN '专业英语（计算机基础）'
        WHEN 'discrete_math' THEN '离散数学'
        WHEN 'h3c_2026_team_mock' THEN '2026 年新华三杯网络安全赛道模拟题（团队赛）'
        WHEN 'h3c_gb0192_main' THEN '新华三 GB0-192 主卷'
        WHEN 'h3c_gb0330_202410' THEN '新华三 GB0-330 练习（2024 年）'
        WHEN 'h3c_gb0372_main' THEN '新华三 GB0-372 主卷'
        WHEN 'h3c_gb0382_main' THEN '新华三 GB0-382 主卷'
        WHEN 'h3c_gb0392_main' THEN '新华三 GB0-392 主卷'
        WHEN 'h3cne' THEN '新华三认证网络工程师（H3CNE）'
        WHEN 'history' THEN '中国近现代史纲要'
        WHEN 'java_programming' THEN 'Java 程序设计'
        WHEN 'maogai_2026_summer' THEN '毛泽东思想和中国特色社会主义理论体系概论'
        WHEN 'mayuan' THEN '马克思主义基本原理'
        WHEN 'sixiu' THEN '思想道德与法治'
        WHEN 'software_engineering_process_tests' THEN '软件工程过程性测试'
        WHEN 'web' THEN 'Web 前端开发'
        WHEN 'xigai' THEN '习近平新时代中国特色社会主义思想概论'
        ELSE fallback END
$$;

CREATE TABLE IF NOT EXISTS quizcraft_subject_name_backup_000012 (
    id uuid PRIMARY KEY, bank_key text NOT NULL, original_name text NOT NULL, applied_name text NOT NULL
);
INSERT INTO quizcraft_subject_name_backup_000012
SELECT id, bank_key, name, quizcraft_subject_name(bank_key,name)
FROM quizcraft_banks WHERE name <> quizcraft_subject_name(bank_key,name)
ON CONFLICT DO NOTHING;

UPDATE quizcraft_banks SET name=quizcraft_subject_name(bank_key,name)
WHERE name <> quizcraft_subject_name(bank_key,name);

CREATE OR REPLACE FUNCTION quizcraft_normalize_bank_name() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    NEW.name := quizcraft_subject_name(NEW.bank_key,NEW.name);
    RETURN NEW;
END $$;
CREATE OR REPLACE TRIGGER quizcraft_bank_display_name
BEFORE INSERT OR UPDATE OF name,bank_key ON quizcraft_banks
FOR EACH ROW EXECUTE FUNCTION quizcraft_normalize_bank_name();
