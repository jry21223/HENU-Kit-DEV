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
    @MainActor func testCampusTrack() {
        let app = open("home")
        let track = app.buttons["橙子跑道，双击查看祝福"]
        XCTAssertTrue(track.waitForExistence(timeout: 10))
        track.doubleTap()
        XCTAssertTrue(app.staticTexts["祝大家考试顺利！"].waitForExistence(timeout: 3))
    }
    @MainActor func testStudyLinks() {
        let app = open("examscope")
        let library = app.buttons["查资料 →"].firstMatch
        XCTAssertTrue(library.waitForExistence(timeout: 10))
        library.tap()
        let query = app.textFields.firstMatch
        XCTAssertTrue(query.waitForExistence(timeout: 5))
        XCTAssertEqual(query.value as? String, "数据结构")
        app.tabBars.buttons["范围墙"].tap()
        app.buttons["去刷题 →"].firstMatch.tap()
        XCTAssertTrue(app.staticTexts["练习设置"].waitForExistence(timeout: 10))
        XCTAssertTrue(app.staticTexts["数据结构"].firstMatch.exists)
        XCTAssertTrue(app.buttons["章节新题优先"].exists)
        XCTAssertTrue(app.buttons["模拟测验"].exists)
        let begin = app.buttons["开始练习 →"]
        XCTAssertTrue(begin.waitForExistence(timeout: 5))
        if !begin.isHittable { app.swipeUp() }
        begin.tap()
        XCTAssertTrue(app.buttons["提交答案"].waitForExistence(timeout: 20))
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
