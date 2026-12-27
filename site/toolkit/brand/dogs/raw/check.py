import sys
from PIL import Image
names=sys.argv[1:]
ims=[Image.open(n).convert('RGBA') for n in names]
W=512
sheet=Image.new('RGBA',(W*len(ims), W*2),(255,255,255,255))
for i,im in enumerate(ims):
    print(names[i], im.mode, im.size, im.getchannel('A').getextrema(), round(sum(1 for v in im.getchannel('A').get_flattened_data() if v==0)/(im.size[0]*im.size[1]),3))
    t=im.resize((W,W))
    sheet.paste(Image.new('RGBA',(W,W),(248,250,252,255)),(i*W,0))
    sheet.paste(Image.new('RGBA',(W,W),(11,21,35,255)),(i*W,W))
    sheet.alpha_composite(t,(i*W,0)); sheet.alpha_composite(t,(i*W,W))
sheet.convert('RGB').save('check-sheet.png')
