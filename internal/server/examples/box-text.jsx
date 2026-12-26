// aeBoxText(comp, "Heading", [80, 90, 800, 160], 96);
// Creates editable point text. Box = [left, top, width, height] in comp pixels.
// Use explicit line breaks. Set a known installed font before measuring if needed.
function aeBoxText(comp, text, box, size) {
    function number(n) { return typeof n === "number" && isFinite(n); }
    if (!(comp instanceof CompItem) || typeof text !== "string" || !/\S/.test(text) ||
            !(box instanceof Array) || box.length !== 4 ||
            !number(box[0]) || !number(box[1]) || !number(box[2]) || !number(box[3]) ||
            box[2] <= 0 || box[3] <= 0 || !number(size) || size < 1 || size > 1296) {
        throw new Error("Check the composition, text, box and font size.");
    }
    var layer = comp.layers.addText(text.replace(/\r\n|\n/g, "\r"));
    layer.startTime = 0;
    layer.inPoint = 0;
    layer.outPoint = comp.duration;
    var source = layer.property("ADBE Text Properties").property("ADBE Text Document");
    var style = source.value;
    style.resetCharStyle();
    style.fontSize = size;
    style.applyFill = true;
    style.fillColor = [1, 1, 1];
    style.applyStroke = false;
    style.justification = ParagraphJustification.CENTER_JUSTIFY;
    source.setValue(style);

    var r = layer.sourceRectAtTime(0, false);
    if (!(r.width > 0 && r.height > 0)) throw new Error("Text has no measurable bounds.");
    var scale = 100 * Math.min(1, box[2] / r.width, box[3] / r.height);
    layer.transform.anchorPoint.setValue([r.left + r.width / 2, r.top + r.height / 2]);
    layer.transform.scale.setValue([scale, scale]);
    layer.transform.position.setValue([box[0] + box[2] / 2, box[1] + box[3] / 2]);
    return layer;
}
