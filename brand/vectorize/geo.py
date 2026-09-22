import numpy as np, cv2
from PIL import Image
from skimage import measure
import os; W=os.path.dirname(os.path.abspath(__file__))
BLUE0=np.array([85.14775,181.02401,214.81112]); BLUE1=np.array([-0.01812,-0.03549,-0.03695])
NAVY0=np.array([28.59293,32.14832,51.5645]);   NAVY1=np.array([0.03622,0.03422,0.03598])
def load(): return np.array(Image.open(W+'/src.png').convert('RGB')).astype(float)
def alphas(im):
    H=im.shape[0]; y=np.arange(H)[:,None,None]+0.0
    cb=BLUE0+BLUE1*y; cn=NAVY0+NAVY1*y
    ab=((255-im)*(255-cb)).sum(-1)/((255-cb)**2).sum(-1)
    an=((255-im)*(255-cn)).sum(-1)/((255-cn)**2).sum(-1)
    rb=np.linalg.norm(im-(255+(cb-255)*ab[...,None]),axis=-1)
    rn=np.linalg.norm(im-(255+(cn-255)*an[...,None]),axis=-1)
    isb=rb<rn
    return np.clip(np.where(isb,ab,0),0,1), np.clip(np.where(~isb,an,0),0,1)
def contours(A):
    P=np.pad(A,2)
    cs=measure.find_contours(P,0.5)
    out=[]
    for c in cs:
        xy=np.stack([c[:,1]-2+0.5,c[:,0]-2+0.5],1)  # svg coords (pixel centers at .5)
        if np.allclose(xy[0],xy[-1]): xy=xy[:-1]
        if len(xy)>20: out.append(xy)
    return out
def area(p): x,y=p[:,0],p[:,1]; return 0.5*np.sum(x*np.roll(y,-1)-np.roll(x,-1)*y)
def resample(p,ds=0.25):
    q=np.vstack([p,p[:1]]); d=np.linalg.norm(np.diff(q,axis=0),axis=1); s=np.r_[0,np.cumsum(d)]
    L=s[-1]; n=int(round(L/ds)); t=np.linspace(0,L,n,endpoint=False)
    return np.stack([np.interp(t,s,q[:,0]),np.interp(t,s,q[:,1])],1), L/n
def smooth_closed(p,sig):
    n=len(p); r=int(4*sig)+1; k=np.exp(-0.5*(np.arange(-r,r+1)/sig)**2); k/=k.sum()
    ext=np.vstack([p[-r:],p,p[:r]])
    return np.stack([np.convolve(ext[:,0],k,'valid'),np.convolve(ext[:,1],k,'valid')],1)
def tangent_angle(p):
    d=np.roll(p,-1,0)-np.roll(p,1,0); a=np.unwrap(np.arctan2(d[:,1],d[:,0])); return a
