CREATE TABLE IF NOT EXISTS library_exam_scopes (
    slug text PRIMARY KEY CHECK (slug ~ '^[a-z0-9][a-z0-9-]{0,79}$'),
    code text NOT NULL DEFAULT '' CHECK (char_length(code) <= 16),
    course_name text NOT NULL CHECK (char_length(course_name) BETWEEN 1 AND 120),
    term text NOT NULL CHECK (char_length(term) BETWEEN 1 AND 64),
    term_label text NOT NULL DEFAULT '' CHECK (char_length(term_label) <= 64),
    college text NOT NULL CHECK (char_length(college) BETWEEN 1 AND 120),
    college_id text NOT NULL DEFAULT '' CHECK (char_length(college_id) <= 64),
    status text NOT NULL CHECK (status IN ('verified', 'needs_review', 'updating')),
    summary text NOT NULL DEFAULT '' CHECK (char_length(summary) <= 2000),
    score_note text NOT NULL DEFAULT '' CHECK (char_length(score_note) <= 1000),
    question_types jsonb NOT NULL DEFAULT '[]'::jsonb CHECK (jsonb_typeof(question_types) = 'array'),
    key_chapters jsonb NOT NULL DEFAULT '[]'::jsonb CHECK (jsonb_typeof(key_chapters) = 'array'),
    high_freq_points jsonb NOT NULL DEFAULT '[]'::jsonb CHECK (jsonb_typeof(high_freq_points) = 'array'),
    excluded_topics jsonb NOT NULL DEFAULT '[]'::jsonb CHECK (jsonb_typeof(excluded_topics) = 'array'),
    study_tips jsonb NOT NULL DEFAULT '[]'::jsonb CHECK (jsonb_typeof(study_tips) = 'array'),
    discrepancy_notes jsonb NOT NULL DEFAULT '[]'::jsonb CHECK (jsonb_typeof(discrepancy_notes) = 'array'),
    keywords jsonb NOT NULL DEFAULT '[]'::jsonb CHECK (jsonb_typeof(keywords) = 'array'),
    linked_library_subject text NOT NULL DEFAULT '' CHECK (char_length(linked_library_subject) <= 120),
    linked_practice_bank text NOT NULL DEFAULT '' CHECK (char_length(linked_practice_bank) <= 120),
    updated_at timestamptz NOT NULL DEFAULT now(),
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS library_exam_scopes_term_college_status_idx
    ON library_exam_scopes (term, college_id, status);

CREATE TABLE IF NOT EXISTS library_exam_scope_submissions (
    submission_id uuid PRIMARY KEY,
    target_slug text CHECK (target_slug IS NULL OR target_slug ~ '^[a-z0-9][a-z0-9-]{0,79}$'),
    course_name text NOT NULL CHECK (char_length(course_name) BETWEEN 2 AND 120),
    term text NOT NULL CHECK (char_length(term) BETWEEN 1 AND 64),
    college text NOT NULL DEFAULT '' CHECK (char_length(college) <= 120),
    payload jsonb NOT NULL CHECK (jsonb_typeof(payload) = 'object'),
    contributor_label text NOT NULL DEFAULT '匿名同学' CHECK (char_length(contributor_label) <= 64),
    source_channel text NOT NULL CHECK (source_channel IN ('web', 'mcp')),
    status text NOT NULL CHECK (status IN ('pending', 'approved', 'rejected')),
    review_note text CHECK (review_note IS NULL OR char_length(review_note) <= 1000),
    reviewer_user_id uuid,
    reviewed_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS library_exam_scope_submissions_status_created_idx
    ON library_exam_scope_submissions (status, created_at DESC);

CREATE INDEX IF NOT EXISTS library_exam_scope_submissions_target_slug_idx
    ON library_exam_scope_submissions (target_slug, created_at DESC);

-- Idempotent seed for the initial 6 courses (never overwrites existing records).
INSERT INTO library_exam_scopes (
    slug, code, course_name, term, term_label, college, college_id, status,
    summary, score_note, question_types, key_chapters, high_freq_points,
    excluded_topics, study_tips, discrepancy_notes, keywords,
    linked_library_subject, linked_practice_bank, updated_at, created_at
) VALUES
(
    'data-structures', '01', '数据结构', '2026-winter', '2026 冬', '软件学院', 'software-college', 'verified',
    '百分制试卷，客观题占 40 分、算法题 10 分、综合应用大题 50 分；四道综合大题集中覆盖树与二叉树、图、查找与排序。',
    '总分 100 分，综合应用大题分值占比最高，建议优先攻克。',
    '[{"type":"单选","detail":"10 题 × 2 分","points":20},{"type":"填空","detail":"10 题 × 1 分","points":10},{"type":"判断","detail":"10 题 × 1 分","points":10},{"type":"算法题","detail":"2 题 × 5 分","points":10,"note":"具体作答形式待复核"},{"type":"综合应用","detail":"4 题（12 / 12 / 13 / 13 分）","points":50}]'::jsonb,
    '["第六章 树与二叉树","第七章 图","第九章 查找","第十章 排序"]'::jsonb,
    '["二叉树的遍历、还原与线索化、哈夫曼树构造","图的深度与广度遍历、最小生成树与单源最短路径","顺序/折半查找过程、二叉排序树与哈希表平均查找长度","经典内排序每趟中间结果、稳定性与时间/空间复杂度对比"]'::jsonb,
    '["Floyd 多源最短路径（已确认不纳入本次期末考查）","B-树与 B+树（课堂有讲授，已确认不纳入本次期末考查）"]'::jsonb,
    '["先练透综合应用四块核心题型，确保 50 分大题拿稳基础步骤分。","复习课本经典核心算法思想，重点掌握过程推演而非死背语法细节。"]'::jsonb,
    '["两道算法题各 5 分说法一致，但考查形式存在「算法分析」「算法设计（不要求写完整代码）」「算法填空」几种转述，建议同时准备思路分析与伪代码。","个别笔记曾将大题记为数组、排序、查找，与多班共识的「树 + 图 + 查找 + 排序」不一致，建议仍以后者为主线复习。"]'::jsonb,
    '["树","二叉树","图","查找","排序","Floyd","B-树","B+树","算法","综合应用"]'::jsonb,
    '数据结构', '数据结构', '2026-12-24T00:00:00Z', '2026-12-24T00:00:00Z'
),
(
    'digital-logic', '02', '数字逻辑', '2026-winter', '2026 冬', '软件学院', 'software-college', 'needs_review',
    '百分制试卷，客观题约占 50 分，计算分析、设计应用与论述题合计 50 分；计算题以平时课堂学过的内容为主。',
    '按百分卷倒推判断题约占 10 分，题量与单题分值待进一步核实。',
    '[{"type":"选择","detail":"15 题 × 2 分","points":30},{"type":"填空","detail":"5 题 × 2 分","points":10},{"type":"判断","detail":"记「10」，未注明单题分值","points":10,"approximate":true,"note":"按百分制倒推约占 10 分"},{"type":"计算分析","detail":"3 题","points":25},{"type":"设计应用","detail":"题量待核","points":15},{"type":"论述","detail":"1 题","points":10}]'::jsonb,
    '["数制与编码转换","逻辑代数基础与化简","组合逻辑电路分析与设计","触发器与时序逻辑基础"]'::jsonb,
    '["常见进制转换、原码/反码/补码与 BCD 码计算","公式法与卡诺图化简逻辑函数（含无关项）","中规模组合逻辑器件（译码器、数据选择器）应用设计","课堂已讲授的典型电路分析与计算例题"]'::jsonb,
    '[]'::jsonb,
    '["优先重做课堂计算例题与组合逻辑电路设计题。","论述题建议提前梳理数字系统设计流程、组合与时序电路特点对比等主干概念。"]'::jsonb,
    '["判断题仅记录了数字 10，尚未确认具体题量。","第七章时序逻辑的考查深度、消除竞争冒险的方法是否纳入以及论述题主题仍待核实。"]'::jsonb,
    '["卡诺图","逻辑化简","组合逻辑","时序逻辑","竞争冒险","计算分析","论述"]'::jsonb,
    '数字逻辑', '数字逻辑', '2026-12-24T00:00:00Z', '2026-12-24T00:00:00Z'
),
(
    'computer-networks', '03', '计算机网络', '2026-winter', '2026 冬', '软件学院', 'software-college', 'needs_review',
    '暂按前五章主线安排复习，涵盖概述、物理层、数据链路层、网络层与运输层；暂未收录完整分值结构。',
    '暂未核实本学期题型分值明细，建议先按前五章建立知识框架。',
    '[]'::jsonb,
    '["第 1 章 概述","第 2 章 物理层","第 3 章 数据链路层","第 4 章 网络层","第 5 章 运输层"]'::jsonb,
    '["OSI 七层模型与 TCP/IP 体系结构、时延与带宽指标计算","信道复用技术、奈氏准则与香农公式基础","成帧、CRC 校验、CSMA/CD 协议与以太网交换机自学习","IPv4 编址、子网划分与 CIDR 聚合、路由表转发与 ARP","TCP/UDP 对比、三次握手与四次挥手、可靠传输与拥塞控制"]'::jsonb,
    '[]'::jsonb,
    '["按自底向上或自顶向下顺序串联五层协议栈，把子网划分与 TCP 状态机计算练熟。","利用课堂阶段测验查漏补缺，同时结合历年综合题熟悉简答与计算问法。"]'::jsonb,
    '["有同学转述第四章仅考查部分内容，但尚无具体删减清单，请勿自行跳过关键协议与子网计算。","「应用层不考」属于同学间讨论口径而非教师正式通知，建议仍浏览 DNS、HTTP 等核心概念。","平时线上五次课堂测验适合巩固基础，不能据此判断会直接出原题。"]'::jsonb,
    '["计网","物理层","数据链路层","网络层","运输层","TCP","IP","子网划分","应用层"]'::jsonb,
    '计算机网络', '计算机网络', '2026-12-24T00:00:00Z', '2026-12-24T00:00:00Z'
),
(
    'probability-statistics-a', '04', '概率论与数理统计 A', '2026-winter', '2026 冬', '公共基础课', 'public-general', 'needs_review',
    '整体复习范围至第七章并涉及少量数理统计内容，注意不同教学班截止小节存在差异。',
    '暂未收录全院统一题型分值表，复习难度显著低于考研压轴题，重在常规计算。',
    '[]'::jsonb,
    '["第 1 章 随机事件与概率","第 2–3 章 随机变量及其分布","第 4 章 随机变量的数字特征","第 5–6 章 大数定律与样本基础","第 7 章 参数估计（少量内容）"]'::jsonb,
    '["条件概率、全概率公式与贝叶斯公式综合应用","二项、泊松、均匀、指数与正态分布的概率计算","二维随机变量联合分布、边缘分布与独立性判定","数学期望、方差、协方差与相关系数计算","第六章抽样分布与常见统计量基础题型"]'::jsonb,
    '[]'::jsonb,
    '["先牢记常见分布的分布律/密度函数及期望方差公式，减少计算卡壳。","对照本教学班课堂笔记确认第七章具体截止小节，避免遗漏。"]'::jsonb,
    '["「考到 7.5」仅对应个别教学班进度，不可直接当作软件学院或其他教学班的统一截止点。","是否考查需查标准正态分布表的计算题尚未最终确认。","部分教学班布置的第六章课后练习（第 1、3、4、5、7、8(2)、9 题）属于平时作业，不等同于考前划题。"]'::jsonb,
    '["概率论","数理统计","第七章","正态分布","贝叶斯","期望","方差","参数估计"]'::jsonb,
    '概率论', '概率论与数理统计', '2026-12-24T00:00:00Z', '2026-12-24T00:00:00Z'
),
(
    'marxism-principles', '05', '马克思主义基本原理概论', '2026-winter', '2026 冬', '公共基础课', 'public-general', 'verified',
    '卷面成绩占 70 分、平时成绩占 30 分；复习以第 1–4 章为主，第 6、7 章涉及少量重点原理，考场需自备涂卡铅笔。',
    '总评构成：卷面 70 分 + 平时 30 分；客观题含判断 10 题及单选/多选共 15 题。',
    '[{"type":"卷面客观题（判断 10 题 + 选择 15 题）","detail":"计入 70 分卷面（单/多选各自题量待核）","points":55,"approximate":true,"note":"由卷面 70 分扣除 15 分论述题推算"},{"type":"卷面论述题","detail":"1 题两小问，每问约 300–400 字","points":15},{"type":"平时成绩","detail":"作业、课堂表现与考勤综合","points":30}]'::jsonb,
    '["第 1–4 章 核心哲学与政治经济学原理（重点）","第 6 章 社会主义的发展及其规律（少量出题）","第 7 章 共产主义崇高理想及其最终实现（少量出题）"]'::jsonb,
    '["区分「两个必然」（历史发展趋势）与「两个决不会」（旧形态消亡与新关系产生的条件，教材约 294 页）","无产阶级历史使命、革命目的、生产资料公有制，以及按资/按劳/按需分配辨析（约 295–297 页）","无产阶级政党领导、共同富裕、共产主义最高理想，以及社会主义发展道路多样性的原因（约 300–311 页）","共产主义社会三个基本特征：物质财富极大丰富、社会关系高度和谐、人的自由而全面发展（约 328–334 页）"]'::jsonb,
    '[]'::jsonb,
    '["考试务必携带 2B 涂卡铅笔与橡皮，客观题注意填涂规范。","论述题两小问每问控制在 300–400 字，先亮明教材原话观点再结合材料分点展开。"]'::jsonb,
    '["选择部分共计 15 题，但单选与多选各自具体题量尚未明确。","第 5 章暂未见单独说明；政治经济学部分（剩余价值、资本有机构成等）是否涉及计算题仍待确认。","课堂重点整理对应部分教学班进度，具体教材页码请以个人所持教材版本核对。"]'::jsonb,
    '["马原","两个必然","两个决不会","剩余价值","论述题","涂卡铅笔","共产主义","政治经济学"]'::jsonb,
    '马原', '马克思主义基本原理', '2026-12-24T00:00:00Z', '2026-12-24T00:00:00Z'
),
(
    'python-development', '06', 'Python 开发与应用', '2026-winter', '2026 冬', '软件学院', 'software-college', 'updating',
    '暂未核实到本学期期末题型、编程题考查要求或具体截止章节，当前处于持续征集状态。',
    '待补充本学期题型分值、是否手写代码及编程题占比，欢迎同课同学投稿。',
    '[]'::jsonb,
    '["待核实本学期具体截止章节"]'::jsonb,
    '["基础语法、流程控制与字符串切片/格式化","列表、元组、字典与集合的常用方法及推导式","函数定义、参数传递、作用域与常见内置函数","文件读写、异常处理与基础面向对象语法"]'::jsonb,
    '[]'::jsonb,
    '["在明确考试范围前，建议先通过刷题保持读程序与基础语法手感。","如任课老师在课堂或通知中公布范围，欢迎点击右上角「投稿范围」帮助同课同学同步。"]'::jsonb,
    '["本学期期末题型、编程题要求与截止章节均暂未核实，已有题库只能用于平时练手，不能替代本班考试范围通知。"]'::jsonb,
    '["Python","编程","列表","字典","函数","文件操作","待补充"]'::jsonb,
    'Python', 'Python', '2026-12-24T00:00:00Z', '2026-12-24T00:00:00Z'
)
ON CONFLICT (slug) DO NOTHING;
