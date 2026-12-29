# HENU Kit for iPhone

学生自主运营 · 非河南大学官方项目

最低 iOS 18.0。Xcode 27.3、Swift 6、SwiftUI 和系统 PDFKit，无第三方依赖。双击 `apps/ios/HENUKit.xcodeproj`，选择 **HENUKit** 和 iPhone 模拟器，按 ⌘R。所有命令从仓库根目录执行。

## 真机签名与服务地址

1. 在 Xcode Settings → Accounts 登录 Apple ID。用数据线连接并信任 iPhone，按设备提示启用开发者模式。
2. 执行 `cp -n apps/ios/Config/Local.xcconfig.example apps/ios/Config/Local.xcconfig`。只在本机文件修改前两行，将 `PRODUCT_BUNDLE_IDENTIFIER` 设为开发者可用的唯一标识，将 `DEVELOPMENT_TEAM` 设为自己的 Team ID。也可在 HENUKit → Signing & Capabilities 中保持 Automatically manage signing 并选择自己的 Team。请勿提交个人配置。
3. 默认服务器为 `https://henukit.cn`。若使用自己的兼容网关，在同一文件取消第三行注释，填入 `HENUKIT_API_BASE_URL = https:/$()/your-domain.example`。保留空变量 `$()`，避免 xcconfig 把连续斜线解析为注释。只填 HTTPS 根地址，无路径、查询参数或末尾斜线。App 会自行拼接 `/api/v1` 与 `/account-auth`。网关需在同一来源完成登录回调并提供相同的会话契约。
4. 选择已连接的 iPhone，按 ⌘R 编译并安装。个人团队受 Apple 的设备注册、标识和签名期限限制。主目标没有额外 entitlements，无需推送、App Group、iCloud、Associated Domains、Widget、Live Activities 或 Apple 登录能力。会话使用本应用默认钥匙串。

默认值位于 [Config/Base.xcconfig](Config/Base.xcconfig)。本机覆盖文件被 Git 忽略。切换账号时先在「我的」退出登录。切换服务器后需要在新服务器登录。

## 模拟器一键安装

```sh
(
  set -e
  UDID=FF375230-BBF8-4402-919F-9592C5B4868A
  BUILD_DIR="$(mktemp -d)"
  xcrun simctl bootstatus "$UDID" -b
  xcodebuild -project apps/ios/HENUKit.xcodeproj -scheme HENUKit \
    -destination "platform=iOS Simulator,id=$UDID" -derivedDataPath "$BUILD_DIR" build
  APP="$BUILD_DIR/Build/Products/Debug-iphonesimulator/HENUKit.app"
  xcrun simctl install "$UDID" "$APP"
  xcrun simctl launch "$UDID" "$(plutil -extract CFBundleIdentifier raw "$APP/Info.plist")"
  open -a Simulator
)
```

## 验证

```sh
UDID=FF375230-BBF8-4402-919F-9592C5B4868A
xcodebuild -project apps/ios/HENUKit.xcodeproj -scheme HENUKit \
  -destination "platform=iOS Simulator,id=$UDID" test -parallel-testing-enabled NO
xcodebuild -project apps/ios/HENUKit.xcodeproj -scheme HENUKitFlows \
  -destination "platform=iOS Simulator,id=$UDID" test -parallel-testing-enabled NO
```

HENUKit 运行离线单测。HENUKitFlows 请在未登录的模拟器上运行，读取公开目录、榜单和 PDF，创建匿名练习，不提交答案。在线问答测试单独启用，会为一道真实题发送一次提示请求。

```sh
xcodebuild -project apps/ios/HENUKit.xcodeproj -scheme HENUKitFlows \
  -destination "platform=iOS Simulator,id=$UDID" test -parallel-testing-enabled NO \
  -only-testing:HENUKitFlows/Flows/testTutorHint 'OTHER_SWIFT_FLAGS=$(inherited) -D LIVE_TUTOR'
```

Debug 下可通过 Xcode Scheme → Run → Arguments 增加 `-UITestScreen` 和一个目标名，支持 `home library pdf practice quiz askai examscope submit changelog more`。quiz 和 askai 会创建真实练习，发送 AI 问题和提交答案均需另行点击。Release 不读取这些导航参数。

## 接口边界

- 目录使用主站的 `practice/catalog`。组题由 QuizCraft 选题，顺序模式按章节整理本组题目，模拟测验逐题提交后统一展示成绩。错题通过当前可用会话与错题记录匹配，单次候选最多 500 题。题目版本不符时拒绝计分，提交重试沿用原答案和幂等键。
- 「未刷」需要登录，组题请求传 `mode=random` 和 `unanswered_only=true`。收到 `409 no_unanswered_questions` 后可切换模式，不回填已答题。
- 网关支持单选、多选、判断、填空。其他类型只允许本次练习暂存。未登录时可匿名练习，个人收藏、错题和统计需登录。
- 范围墙的内置六科取自 Portal。按学院进入课程与详情。2026 冬考期仅匹配该学期、同一课程标识的主站脱敏排考记录，最终安排以教务系统为准。主站更新日志同步到 NO.07。投稿需要明确点击，未收到待审核回执时可复制草稿。缓存只保存公开目录和已打开的 PDF。
- 在「我的」底部双击校园跑道可查看祝福。四座建筑插图来自 PR #761，许可见 [OrangeRun-LICENSE.txt](HENUKit/OrangeRun-LICENSE.txt)。
