# Kiddowntiktok

Ứng dụng Windows tải video TikTok MP4 theo danh sách link, quản lý thư viện và xem video ngay trong ứng dụng.

## Tải và cài đặt

[Tải bộ cài Kiddowntiktok cho Windows x64](https://github.com/kidlost1412/Kiddowntiktok/releases/latest/download/Kiddowntiktok-Setup.exe)

Vào **Releases**, mở bản phát hành mới nhất và tải **Kiddowntiktok-Setup.exe** trong phần **Assets**. Chạy file để cài vào tài khoản Windows hiện tại. Bộ cài tạo biểu tượng Kiddowntiktok trên Desktop và trong Start Menu, đồng thời cung cấp trình gỡ cài đặt.

Yêu cầu Windows x64 và Microsoft Edge WebView2 Runtime. Windows thường có sẵn runtime này. Nếu máy thiếu, cài runtime từ [Microsoft](https://developer.microsoft.com/microsoft-edge/webview2/).

Bộ cài hiện chưa ký chứng thư số. Windows có thể hiển thị cảnh báo nhà phát hành chưa xác định.

## Sử dụng

1. Dán danh sách link TikTok, mỗi dòng một link, hoặc nhập file TXT.
2. Chọn thư mục lưu và số video tải đồng thời.
3. Nhấn **Bắt đầu tải**. Có thể dừng và tiếp tục hàng đợi, bỏ qua video đã tải còn tồn tại trên máy.
4. Mở **Thư viện** để xem, sắp xếp, đưa video vào thùng rác của ứng dụng và khôi phục.

Ứng dụng hỗ trợ tối đa 10 tác vụ đồng thời và tự giảm tốc khi nguồn giới hạn truy cập. Có tùy chọn gộp theo tài khoản, gom thư mục và sao chép MP4 vào một nơi.

## Nguồn tải và giới hạn

Chế độ tự động thử trích xuất trực tiếp từ TikTok trước, sau đó có thể gửi link video đến TikWM để tìm nguồn MP4. Chế độ chỉ TikTok trực tiếp tắt bước dự phòng này. Một số video gắn giỏ hàng hoặc quảng cáo yêu cầu ứng dụng TikTok và có thể tải thất bại. Phiên đăng nhập web chưa giải quyết được trường hợp video mẫu đã kiểm tra. Khả năng tải phụ thuộc vào video, khu vực và thay đổi từ nguồn.

Ứng dụng chọn chất lượng tốt nhất trong những định dạng nguồn trả về mà bộ tải hỗ trợ. Chất lượng và khả năng tải mọi video chưa được bảo đảm.

FFmpeg và FFprobe được sử dụng khi có trong PATH để tạo ảnh xem trước, kiểm tra media và chuyển đổi video cần tương thích. Bộ cài hiện chưa kèm hai công cụ này. Trình xem MP4 sử dụng khả năng giải mã của WebView2.

Chỉ tải nội dung mà bạn có quyền lưu và sử dụng. Khi gỡ cài đặt, dữ liệu cấu hình, hàng đợi và dữ liệu ứng dụng trong AppData được xóa. Hãy khôi phục video trong thùng rác ứng dụng trước khi gỡ nếu muốn giữ chúng.

## Biên dịch

Cài Go theo phiên bản trong `go.mod`, chạy trên Windows x64.

```powershell
go build -trimpath -ldflags "-H=windowsgui -s -w" -o Kiddowntiktok.exe .
ISCC.exe Kiddowntiktok.iss
```

Inno Setup tạo `Kiddowntiktok-Setup.exe` tại thư mục `../../outputs`. Font Be Vietnam Pro đi kèm theo giấy phép OFL trong thư mục `ui`.
