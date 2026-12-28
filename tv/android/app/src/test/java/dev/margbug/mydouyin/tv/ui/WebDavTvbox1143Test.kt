package dev.margbug.mydouyin.tv.ui

import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.WebDavResult
import org.junit.Assert.assertEquals
import org.junit.Test

/** #1143: WebDAV 上传 and 恢复 tell MyTV's subscriptions along with the logins, and an older core's reply still reads. */
class WebDavTvbox1143Test {
    @Test fun toastsCountTheSubscriptionsOnlyWhenThereAreAny() {
        assertEquals("已上传到 WebDAV（云端共 2 个登录文件、3 个影视订阅源）", webdavUploadedMessage(WebDavResult(2, 3)))
        assertEquals("已上传到 WebDAV（云端共 2 个登录文件）", webdavUploadedMessage(WebDavResult(2, 0)))
        assertEquals("已从 WebDAV 恢复 0 个登录文件、3 个影视订阅源", webdavRestoredMessage(WebDavResult(0, 3)))
        assertEquals("已从 WebDAV 恢复 4 个登录文件", webdavRestoredMessage(WebDavResult(4, 0)))
    }

    @Test fun aReplyWithoutTheFieldIsNoSubscriptions() {
        assertEquals(WebDavResult(3, 0), CoreJson.decodeFromString(WebDavResult.serializer(), """{"logins":3}"""))
    }
}
