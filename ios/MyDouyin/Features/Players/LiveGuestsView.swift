import UIKit

/// The names of who is on mic in a live room besides its host (#1973), as the Android app has them: small in the
/// lower right corner of each one's part of the picture, or in a line over the chat where there is no room for that.
final class LiveGuestsView: UIView {
    /// How far down names may be on the picture: the chat's lines begin under it, and a room of four or eight ends over it.
    static let floor: CGFloat = 0.67
    private static let minSeatWidth: CGFloat = 64

    var onOpen: ((CoreLiveGuest) -> Void)?
    /// Where the line of names without a place ends.
    var rowBottom: CGFloat = 0 { didSet { if rowBottom != oldValue { setNeedsLayout() } } }

    private var guests: [CoreLiveGuest] = []
    private var picture: CGRect?
    private var tags: [LiveGuestTag] = []
    private let row = UIScrollView()

    override init(frame: CGRect) {
        super.init(frame: frame)
        row.showsHorizontalScrollIndicator = false
        addSubview(row)
    }

    required init?(coder: NSCoder) {
        fatalError("init(coder:) has not been implemented")
    }

    /// `picture` is where the video shows in this view, nil while there is none or it is turned or mirrored.
    func show(_ guests: [CoreLiveGuest], on picture: CGRect?) {
        guard guests != self.guests || picture != self.picture else { return }
        if guests != self.guests {
            tags.forEach { $0.removeFromSuperview() }
            tags = guests.map { guest in
                let tag = LiveGuestTag(guest)
                tag.addAction(UIAction { [weak self] _ in self?.onOpen?(guest) }, for: .touchUpInside)
                return tag
            }
        }
        self.guests = guests
        self.picture = picture
        setNeedsLayout()
    }

    /// The part of `picture` that is `seat`'s, when a name fits there: wide enough, and over the chat.
    static func frame(of seat: CoreLiveSeat?, on picture: CGRect?, in bounds: CGRect) -> CGRect? {
        guard let seat, let picture, picture.width > 0, picture.height > 0 else { return nil }
        let whole = CGRect(
            x: picture.minX + picture.width * seat.x, y: picture.minY + picture.height * seat.y,
            width: picture.width * seat.w, height: picture.height * seat.h
        )
        // 铺满裁剪 cuts the sides off.
        let shown = CGRect(x: max(whole.minX, 0), y: whole.minY, width: min(whole.maxX, bounds.width) - max(whole.minX, 0), height: whole.height)
        let lowest = bounds.height * (bounds.height >= bounds.width ? floor : 0.85)
        return shown.width >= minSeatWidth && shown.minY >= 0 && shown.maxY <= lowest ? shown : nil
    }

    override func layoutSubviews() {
        super.layoutSubviews()
        var x: CGFloat = 0
        for (guest, tag) in zip(guests, tags) {
            let size = tag.sizeThatFits(bounds.size)
            if let seat = Self.frame(of: guest.seat, on: picture, in: bounds) {
                if tag.superview !== self { addSubview(tag) }
                let width = min(size.width, seat.width)
                tag.frame = CGRect(x: seat.maxX - width, y: seat.maxY - size.height, width: width, height: size.height)
            } else {
                if tag.superview !== row { row.addSubview(tag) }
                tag.frame = CGRect(x: x, y: 0, width: min(size.width, 160), height: size.height)
                x = tag.frame.maxX
            }
        }
        row.isHidden = x == 0
        row.contentSize = CGSize(width: x, height: LiveGuestTag.height)
        row.frame = CGRect(x: 6, y: rowBottom - LiveGuestTag.height, width: bounds.width - 12, height: LiveGuestTag.height)
    }

    /// Only the names take a touch: the picture under them is the feed's to tap and swipe.
    override func hitTest(_ point: CGPoint, with event: UIEvent?) -> UIView? {
        let hit = super.hitTest(point, with: event)
        return hit === self || hit === row ? nil : hit
    }
}

/// One name: a small pill, which a finger finds from a little outside it.
final class LiveGuestTag: UIControl {
    static let height: CGFloat = 36
    private static let margins = UIEdgeInsets(top: 10, left: 6, bottom: 6, right: 6)
    private let pill = UILabel()

    init(_ guest: CoreLiveGuest) {
        super.init(frame: .zero)
        pill.text = guest.name
        pill.font = .systemFont(ofSize: 11, weight: .medium)
        pill.textColor = UIColor(white: 1, alpha: 0.95)
        pill.textAlignment = .center
        pill.backgroundColor = UIColor.black.withAlphaComponent(0.45)
        pill.layer.cornerRadius = 10
        pill.clipsToBounds = true
        addSubview(pill)
        isAccessibilityElement = true
        accessibilityTraits = .button
        accessibilityLabel = guest.name
        accessibilityHint = guest.id.isEmpty ? "打开主页" : "进入直播间"
    }

    required init?(coder: NSCoder) {
        fatalError("init(coder:) has not been implemented")
    }

    override func sizeThatFits(_ size: CGSize) -> CGSize {
        CGSize(width: ceil(pill.intrinsicContentSize.width) + 16 + Self.margins.left + Self.margins.right, height: Self.height)
    }

    override func layoutSubviews() {
        super.layoutSubviews()
        pill.frame = bounds.inset(by: Self.margins)
    }

    override func point(inside point: CGPoint, with event: UIEvent?) -> Bool { bounds.contains(point) }
}
