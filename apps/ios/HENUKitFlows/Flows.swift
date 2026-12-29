import XCTest

// Run explicitly on a signed-out simulator. These tests use the public catalog.
final class Flows: XCTestCase {
    @MainActor func open(_ screen: String) -> XCUIApplication {
        continueAfterFailure = false
        let app = XCUIApplication()
        app.launchArguments = [
            "-AppleLanguages", "(zh-Hans)", "-AppleLocale", "zh_CN", "-UITestScreen", screen, "-lessMotion",
            screen == "quiz" ? "NO" : "YES",
        ]
        app.launch()
        return app
    }
    @MainActor func testAnimatedNavigation() {
        let app = XCUIApplication()
        continueAfterFailure = false
        app.launchArguments = ["-AppleLanguages", "(zh-Hans)", "-AppleLocale", "zh_CN", "-lessMotion", "NO"]
        app.launch()
        XCTAssertTrue(app.buttons["nav.0"].waitForExistence(timeout: 10))
        // Exercise the off-main display link while screens and the tab marker animate.
        for tab in [1, 2, 3, 4, 0, 2, 3, 0, 4, 2, 3] {
            app.buttons["nav.\(tab)"].tap()
            XCTAssertTrue(app.buttons["nav.\(tab)"].isSelected)
        }
        XCTAssertTrue(app.buttons["软件学院"].waitForExistence(timeout: 5))
    }

    @MainActor func testCampusTrack() {
        let app = open("more")
        let track = app.buttons["橙子跑道，双击查看祝福"]
        XCTAssertTrue(track.waitForExistence(timeout: 10))
        if !track.isHittable { app.swipeUp() }
        track.doubleTap()
        XCTAssertTrue(app.staticTexts["祝大家考试顺利！"].waitForExistence(timeout: 3))
    }
    @MainActor func testStudyLinks() {
        let app = open("examscope")
        XCTAssertFalse(app.buttons["查资料"].firstMatch.exists)
        let college = app.buttons["软件学院"]
        XCTAssertTrue(college.waitForExistence(timeout: 10))
        college.tap()
        let course = app.buttons["数据结构"]
        XCTAssertTrue(course.waitForExistence(timeout: 5))
        XCTAssertFalse(app.buttons["查资料"].firstMatch.exists)
        course.tap()
        let library = app.buttons["查资料"].firstMatch
        XCTAssertTrue(library.waitForExistence(timeout: 10))
        library.tap()
        let query = app.textFields.firstMatch
        XCTAssertTrue(query.waitForExistence(timeout: 5))
        XCTAssertEqual(query.value as? String, "数据结构")
        app.buttons["nav.3"].tap()
        app.buttons["去刷题"].firstMatch.tap()
        XCTAssertTrue(app.staticTexts["练习设置"].waitForExistence(timeout: 10))
        XCTAssertEqual(app.descendants(matching: .any)["setup.bank"].firstMatch.label, "数据结构")
        XCTAssertTrue(app.buttons["章节新题优先"].exists)
        XCTAssertTrue(app.buttons["模拟测验"].exists)
        app.buttons["未刷"].tap()
        XCTAssertTrue(app.buttons["登录后练未刷题"].waitForExistence(timeout: 5))
        app.buttons["随机新题优先"].tap()
        let begin = app.buttons["开始练习 →"]
        XCTAssertTrue(begin.waitForExistence(timeout: 5))
        if !begin.isHittable { app.swipeUp() }
        begin.tap()
        XCTAssertTrue(app.buttons["提交答案"].waitForExistence(timeout: 20))
    }

    @MainActor func testDifferentExamDates() {
        let app = open("examscope")
        let college = app.buttons["公共基础课"]
        XCTAssertTrue(college.waitForExistence(timeout: 8))
        college.tap()
        app.buttons["概率论与数理统计 A"].tap()
        XCTAssertTrue(app.staticTexts["同一课程分院排考，请核对所在学院。"].exists)
        XCTAssertTrue(app.staticTexts["2027-01-10   14:30–16:30"].exists)
        XCTAssertTrue(app.staticTexts["2027-01-05   10:50–12:50"].exists)
        app.buttons["scope.back"].tap()
        app.buttons["scope.back"].tap()
        app.buttons["人工智能学院"].tap()
        XCTAssertTrue(app.textFields["学院或课程归属"].waitForExistence(timeout: 5))
        XCTAssertEqual(app.textFields["学院或课程归属"].value as? String, "人工智能学院")
    }

    @MainActor func testFilteredFavorites() {
        let app = open("examscope")
        XCTAssertTrue(app.buttons["软件学院"].waitForExistence(timeout: 10))
        app.buttons["软件学院"].tap()
        app.buttons["数据结构"].tap()
        app.buttons["去刷题"].tap()
        XCTAssertTrue(app.staticTexts["练习设置"].waitForExistence(timeout: 10))
        app.buttons["关闭"].firstMatch.tap()
        app.buttons["收藏夹"].tap()
        XCTAssertTrue(app.staticTexts["练习设置"].waitForExistence(timeout: 5))
        XCTAssertEqual(app.descendants(matching: .any)["setup.bank"].firstMatch.label, "数据结构")
    }
    @MainActor func testLibraryBoard() {
        let app = open("library")
        let button = app.buttons["贡献榜"]
        XCTAssertTrue(button.waitForExistence(timeout: 10))
        button.tap()
        XCTAssertTrue(app.staticTexts["01"].firstMatch.waitForExistence(timeout: 15))
    }
    @MainActor func testPageJump() {
        let app = open("pdf")
        let next = app.buttons["下一页"]
        XCTAssertTrue(next.waitForExistence(timeout: 25))
        next.tap()
        XCTAssertTrue(
            app.staticTexts.matching(NSPredicate(format: "label BEGINSWITH %@", "2 / ")).firstMatch
                .waitForExistence(timeout: 5))
    }

    @MainActor func testRanking() {
        let app = open("practice")
        let button = app.buttons["刷题榜"]
        XCTAssertTrue(button.waitForExistence(timeout: 10))
        button.tap()
        XCTAssertTrue(app.staticTexts["01"].firstMatch.waitForExistence(timeout: 15))
    }

    #if CAPTURE_STUDY
        @MainActor func testStudyTour() {
            let app = XCUIApplication()
            continueAfterFailure = false
            app.launchArguments = [
                "-AppleLanguages", "(zh-Hans)", "-AppleLocale", "zh_CN", "-last", "2", "-appearance", "1",
                "-lessMotion", "NO",
            ]
            app.launch()
            XCTAssertTrue(app.buttons["nav.1"].waitForExistence(timeout: 10))
            func capture(_ title: String) {
                Thread.sleep(forTimeInterval: 0.72)
                let image = XCTAttachment(
                    data: XCUIScreen.main.screenshot().pngRepresentation, uniformTypeIdentifier: "public.png")
                image.name = title + ".png"
                image.lifetime = .keepAlways
                add(image)
            }
            func tap(_ id: String) {
                let button = app.buttons[id].firstMatch
                if !button.exists { XCTAssertTrue(button.waitForExistence(timeout: 4)) }
                button.tap()
            }
            XCTAssertTrue(app.staticTexts["资料"].waitForExistence(timeout: 10))
            capture("Home")
            let a = app.coordinate(withNormalizedOffset: CGVector(dx: 0.84, dy: 0.26))
            let b = app.coordinate(withNormalizedOffset: CGVector(dx: 0.56, dy: 0.31))
            a.press(forDuration: 0.25, thenDragTo: b)
            tap("nav.1")
            capture("Library")
            app.swipeUp()
            capture("LibraryScroll")
            tap("nav.2")
            capture("Practice")
            tap("nav.3")
            capture("Wall")
            tap("软件学院")
            capture("Courses")
            tap("数据结构")
            capture("Detail")
            app.swipeUp()
            capture("Chapters")
            app.swipeDown()
            tap("scope.back")
            tap("scope.back")
            tap("公共基础课")
            tap("概率论与数理统计 A")
            capture("Schedule")
            tap("去刷题")
            tap("未刷")
            capture("Unanswered")
            tap("关闭")
            tap("nav.4")
            app.swipeUp()
            capture("More")
            app.buttons["橙子跑道，双击查看祝福"].doubleTap()
            capture("Orange")
            tap("更新日志")
            capture("Log")
            tap("NO.06")
            capture("Previous")
        }
    #endif

    #if LIVE_TUTOR
        // Explicit opt-in. Sends one request for a hint, never an answer submission.
        @MainActor func testTutorHint() {
            let app = open("quiz")
            let tutor = app.buttons["问 AI"]
            XCTAssertTrue(tutor.waitForExistence(timeout: 30))
            save("Question")
            tutor.tap()
            let send = app.buttons["发送问题"]
            XCTAssertTrue(send.waitForExistence(timeout: 10))
            save("Drawer")
            send.tap()
            let reply = app.otherElements["tutorReply"].firstMatch
            XCTAssertTrue(reply.waitForExistence(timeout: 30))
            Thread.sleep(forTimeInterval: 0.8)
            save("Stream")
        }

        @MainActor func save(_ name: String) {
            let attachment = XCTAttachment(
                data: XCUIScreen.main.screenshot().pngRepresentation, uniformTypeIdentifier: "public.png")
            attachment.name = name + ".png"
            attachment.lifetime = .keepAlways
            add(attachment)
        }
    #endif
}
